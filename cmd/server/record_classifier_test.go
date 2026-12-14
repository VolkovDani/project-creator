package main

import "testing"

func TestRecordClassifierRequiresExplicitLocalReview(t *testing.T) {
	env := map[string]string{"PROJECT_CREATOR_OLLAMA_URL": "http://ollama:11434"}
	get := func(key string) string { return env[key] }
	c, err := configuredRecordClassifier(get)
	if err != nil || c != nil {
		t.Fatal("unexpected default classifier", err)
	}
	env["PROJECT_CREATOR_RECORD_CLASSIFIER"] = "laya-review"
	c, err = configuredRecordClassifier(get)
	if err != nil || c == nil || c.Model() != "laya:322m-multilingual-bf16" {
		t.Fatal("missing local adapter", err)
	}
	layaProfile := c.Profile()
	env["PROJECT_CREATOR_RECORD_CLASSIFIER"] = "systemone-review"
	env["PROJECT_CREATOR_RECORD_CLASSIFIER_MODEL"] = c.Model()
	env["PROJECT_CREATOR_RECORD_CLASSIFIER_DIGEST"] = c.Digest()
	c, err = configuredRecordClassifier(get)
	if err != nil || c == nil || c.Profile() != layaProfile {
		t.Fatal("explicit Laya configuration changed the historical profile", err)
	}
	env["PROJECT_CREATOR_RECORD_CLASSIFIER_MODEL"] = "d3:4b"
	delete(env, "PROJECT_CREATOR_RECORD_CLASSIFIER_DIGEST")
	if _, err := configuredRecordClassifier(get); err == nil {
		t.Fatal("missing digest accepted")
	}
	env["PROJECT_CREATOR_RECORD_CLASSIFIER_DIGEST"] = "sha256:2c571f91caf64c47b6ca6bd3adc1daa07dbb84ead8e9489758498cc7e11e533d"
	c, err = configuredRecordClassifier(get)
	if err != nil || c == nil || c.Model() != "d3:4b" || c.Digest() != "2c571f91caf64c47b6ca6bd3adc1daa07dbb84ead8e9489758498cc7e11e533d" || c.Profile() == layaProfile {
		t.Fatal("missing distinct pinned D3 profile", err)
	}
	env["PROJECT_CREATOR_RECORD_CLASSIFIER_MODEL"] = "other-local-decision:1b"
	env["PROJECT_CREATOR_RECORD_CLASSIFIER_DIGEST"] = "8862558d6820aa79def12b502bf021ba9149d29f51cbdf02e79bcaf71f073715"
	c, err = configuredRecordClassifier(get)
	if err != nil || c == nil || c.Model() != env["PROJECT_CREATOR_RECORD_CLASSIFIER_MODEL"] || c.Digest() != env["PROJECT_CREATOR_RECORD_CLASSIFIER_DIGEST"] {
		t.Fatal("configured model was not selected", err)
	}
	env["PROJECT_CREATOR_RECORD_CLASSIFIER_URL"] = "https://example.org"
	if _, err := configuredRecordClassifier(get); err == nil {
		t.Fatal("external URL accepted")
	}
	env["PROJECT_CREATOR_RECORD_CLASSIFIER"] = "other"
	if _, err := configuredRecordClassifier(get); err == nil {
		t.Fatal("unexpected provider accepted")
	}
}

func TestDirectRecordClassifierUsesPinnedRuntimeProfile(t *testing.T) {
	env := map[string]string{
		"PROJECT_CREATOR_RECORD_CLASSIFIER":     "laya-review",
		"PROJECT_CREATOR_RECORD_CLASSIFIER_URL": "http://127.0.0.1:11434",
	}
	get := func(key string) string { return env[key] }
	legacy, err := configuredRecordClassifier(get)
	if err != nil {
		t.Fatal(err)
	}
	env["PROJECT_CREATOR_RECORD_CLASSIFIER_URL"] = "http://ollama:11434"
	alias, err := configuredRecordClassifier(get)
	if err != nil || alias.Profile() != legacy.Profile() {
		t.Fatalf("standalone ollama hostname lost legacy profile: %v", err)
	}
	env["PROJECT_CREATOR_BUNDLED_OLLAMA_VERSION"] = "0.40.21"
	bundled, err := configuredRecordClassifier(get)
	if err != nil || bundled.Profile() == legacy.Profile() {
		t.Fatalf("bundled Ollama reused legacy profile: %v", err)
	}
	env["PROJECT_CREATOR_RECORD_CLASSIFIER_OLLAMA_VERSION"] = "0.40.18"
	previous, err := configuredRecordClassifier(get)
	if err != nil || previous.Profile() == bundled.Profile() || previous.Profile() == legacy.Profile() {
		t.Fatalf("previous Ollama pin lost its distinct profile: %v", err)
	}
	env["PROJECT_CREATOR_RECORD_CLASSIFIER_OLLAMA_VERSION"] = "0.40.16"
	explicit, err := configuredRecordClassifier(get)
	if err != nil || explicit.Profile() != legacy.Profile() {
		t.Fatalf("lost legacy queue identity: %v", err)
	}
	env["PROJECT_CREATOR_RECORD_CLASSIFIER_OLLAMA_VERSION"] = "0.40.19"
	if _, err := configuredRecordClassifier(get); err == nil {
		t.Fatal("unverified release accepted")
	}
}

func TestRecordClassifierManagedRuntimeRequiresExplicitPinAndEndpoint(t *testing.T) {
	const digest = "2c571f91caf64c47b6ca6bd3adc1daa07dbb84ead8e9489758498cc7e11e533d"
	env := map[string]string{
		"PROJECT_CREATOR_RECORD_CLASSIFIER":        "systemone-review",
		"PROJECT_CREATOR_RECORD_CLASSIFIER_MODEL":  "d3:4b",
		"PROJECT_CREATOR_RECORD_CLASSIFIER_DIGEST": "sha256:" + digest,
		"PROJECT_CREATOR_OLLAMA_URL":               "http://ollama:11434",
	}
	get := func(key string) string { return env[key] }
	legacy, err := configuredRecordClassifier(get)
	if err != nil {
		t.Fatal(err)
	}
	env["PROJECT_CREATOR_RECORD_CLASSIFIER_RUNTIME"] = "ollama"
	direct, err := configuredRecordClassifier(get)
	if err != nil || direct == nil || direct.Profile() != legacy.Profile() {
		t.Fatalf("explicit Ollama changed implicit legacy configuration: %v", err)
	}

	env["PROJECT_CREATOR_RECORD_CLASSIFIER_RUNTIME"] = "managed"
	if _, err := configuredRecordClassifier(get); err == nil {
		t.Fatal("managed route silently used Ollama")
	}
	env["PROJECT_CREATOR_RECORD_CLASSIFIER_URL"] = "http://models-configurator:8317/v1"
	if _, err := configuredRecordClassifier(get); err == nil {
		t.Fatal("managed route accepted missing profile")
	}
	env["PROJECT_CREATOR_RECORD_CLASSIFIER_PROFILE"] = "ollama.d3." + digest
	managed, err := configuredRecordClassifier(get)
	if err != nil || managed == nil || managed.Profile() == legacy.Profile() || managed.Model() != legacy.Model() || managed.Digest() != digest {
		t.Fatalf("managed decision route lost original artifact identity or reused the direct profile: %v, %v", managed, err)
	}
	env["PROJECT_CREATOR_RECORD_CLASSIFIER_PROFILE"] = "ollama.d3-other." + digest
	different, err := configuredRecordClassifier(get)
	if err != nil || different == nil || different.Profile() == managed.Profile() {
		t.Fatalf("different managed profile reused the first profile identity: %v, %v", different, err)
	}

	env["PROJECT_CREATOR_RECORD_CLASSIFIER"] = "laya-review"
	laya, err := configuredRecordClassifier(get)
	if err != nil || laya == nil || laya.Model() != "laya:322m-multilingual-bf16" ||
		laya.Digest() != "c1242e4a83f0e1cb58f0f191a65bbc5d3306fae274d152b8229ec574999d465d" {
		t.Fatalf("Laya pin changed: %v, %v", laya, err)
	}
	env["PROJECT_CREATOR_RECORD_CLASSIFIER_RUNTIME"] = "other"
	if _, err := configuredRecordClassifier(get); err == nil {
		t.Fatal("managed route accepted unknown runtime")
	}
}

func TestManagedVLLMRevisionConfiguration(t *testing.T) {
	const profile = "vllm.review.2c571f91caf64c47b6ca6bd3adc1daa07dbb84ead8e9489758498cc7e11e533d"
	env := map[string]string{
		"PROJECT_CREATOR_RECORD_CLASSIFIER":         "systemone-review",
		"PROJECT_CREATOR_RECORD_CLASSIFIER_RUNTIME": "managed",
		"PROJECT_CREATOR_RECORD_CLASSIFIER_URL":     "http://models-configurator/v1",
		"PROJECT_CREATOR_RECORD_CLASSIFIER_MODEL":   "d3-mini",
		"PROJECT_CREATOR_RECORD_CLASSIFIER_PROFILE": profile,
	}
	classifier, err := configuredRecordClassifier(func(key string) string { return env[key] })
	if err != nil || classifier.Digest() != profile || classifier.Model() != "d3-mini" {
		t.Fatalf("managed profile without a duplicate artifact pin: %v, %v", classifier, err)
	}
}

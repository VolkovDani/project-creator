package projectchat

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/VolkovDani/project-creator/internal/rag"
)

func TestCheckedExcerpt(t *testing.T) {
	base := rag.Hit{ProjectID: "P", RequirementID: "R", Version: 4, SourceText: "Я 📦 заказ", Text: "📦", Start: 2, End: 3}
	for _, tc := range []struct {
		name, source, text string
		start, end         int
	}{
		{"emoji", base.SourceText, "📦", 2, 3},
		{"last word", base.SourceText, "заказ", 4, 9},
		{"second occurrence", "да да", "да", 3, 5},
		{"decomposed", "e\u0301", "e\u0301", 0, 2},
		{"spaces and CRLF", "  а\r\nб", "  а\r\n", 0, 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hit := base
			hit.SourceText, hit.Text, hit.Start, hit.End = tc.source, tc.text, tc.start, tc.end
			got, ok := checkedExcerpt("P", hit)
			want := Excerpt{Ref: Ref{Kind: "requirement", ProjectID: "P", ID: "R", Version: 4, URL: fmt.Sprintf("/projects/P/requirements?requirement=R&version=4&start=%d&end=%d#requirement-R", tc.start, tc.end)}, Quote: tc.text, Start: tc.start, End: tc.end}
			if !ok || got != want {
				t.Fatalf("checkedExcerpt = %+v, %v; want %+v, true", got, ok, want)
			}
		})
	}

	for _, tc := range []struct {
		name    string
		project string
		change  func(*rag.Hit)
	}{
		{"empty expected project", "", func(*rag.Hit) {}},
		{"other project", "P", func(h *rag.Hit) { h.ProjectID = "Q" }},
		{"missing project", "P", func(h *rag.Hit) { h.ProjectID = "" }},
		{"missing requirement", "P", func(h *rag.Hit) { h.RequirementID = "" }},
		{"invalid version", "P", func(h *rag.Hit) { h.Version = 0 }},
		{"wrong text", "P", func(h *rag.Hit) { h.Text = "заказ" }},
		{"empty span", "P", func(h *rag.Hit) { h.End = h.Start }},
		{"negative start", "P", func(h *rag.Hit) { h.Start = -1 }},
		{"reversed", "P", func(h *rag.Hit) { h.Start, h.End = 3, 2 }},
		{"oversized", "P", func(h *rag.Hit) { h.End = 10 }},
		{"invalid source UTF-8", "P", func(h *rag.Hit) { h.SourceText += "\xff" }},
		{"invalid text UTF-8", "P", func(h *rag.Hit) { h.Text = "\xff" }},
		{"normalized differs", "P", func(h *rag.Hit) { h.SourceText, h.Text, h.Start, h.End = "e\u0301", "é", 0, 2 }},
		{"blank", "P", func(h *rag.Hit) { h.Text, h.Start, h.End = " ", 1, 2 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hit := base
			tc.change(&hit)
			got, ok := checkedExcerpt(tc.project, hit)
			if ok || got != (Excerpt{}) {
				t.Fatalf("rejected hit leaked result %+v, %v", got, ok)
			}
		})
	}

	t.Run("wire projection", func(t *testing.T) {
		hit := base
		hit.RequirementID, hit.Version = "r7", 3
		got, ok := checkedExcerpt("P", hit)
		if !ok {
			t.Fatal("valid excerpt rejected")
		}
		data, err := json.Marshal(toExcerptDTO(got))
		if err != nil {
			t.Fatal(err)
		}
		var actual map[string]any
		if err := json.Unmarshal(data, &actual); err != nil {
			t.Fatal(err)
		}
		want := map[string]any{"requirementId": "r7", "version": float64(3), "start": float64(2), "end": float64(3), "text": "📦"}
		if !reflect.DeepEqual(actual, want) {
			t.Fatalf("wire projection = %s; want %+v", data, want)
		}
	})
}

func TestCheckedExcerptSplitRoundTrip(t *testing.T) {
	source := strings.Repeat("Я 📦 заказ.\r\n", 150)
	chunks := rag.Split(source)
	if len(chunks) < 2 {
		t.Fatal("expected multiple chunks")
	}
	for _, chunk := range chunks {
		hit := rag.Hit{ProjectID: "P", RequirementID: "R", Version: 1, SourceText: source, Text: chunk.Text, Start: chunk.Start, End: chunk.End}
		got, ok := checkedExcerpt("P", hit)
		if !ok || got.Quote != chunk.Text || got.Start != chunk.Start || got.End != chunk.End {
			t.Fatalf("chunk %+v rejected or changed: %+v, %v", chunk, got, ok)
		}
	}
}

-- Derived forms never enter glossary_terms.variants or the inference context.
CREATE TABLE glossary_form_sources (
 workspace TEXT NOT NULL, project_id TEXT NOT NULL,
 source_id TEXT PRIMARY KEY REFERENCES requirements(id) ON DELETE CASCADE,
 source_version INTEGER NOT NULL CHECK (source_version > 0),
 matches JSONB NOT NULL CHECK (jsonb_typeof(matches) = 'array'),
 FOREIGN KEY (workspace, project_id) REFERENCES projects(workspace,id) ON DELETE CASCADE
);
CREATE INDEX glossary_form_project ON glossary_form_sources(workspace, project_id);

-- A decision may cover a spelling, a derived role, or just one homonym in
-- one source revision. The application derives the key from validated data.
CREATE TABLE glossary_form_decisions (
 workspace TEXT NOT NULL, project_id TEXT NOT NULL,
 term_id TEXT NOT NULL REFERENCES glossary_terms(id) ON DELETE CASCADE,
 decision_key TEXT PRIMARY KEY,
 status TEXT NOT NULL CHECK (status IN ('accepted','excluded')),
 source_id TEXT, source_version INTEGER, span_start INTEGER, span_end INTEGER,
 FOREIGN KEY (workspace, project_id) REFERENCES projects(workspace,id) ON DELETE CASCADE,
 FOREIGN KEY (source_id,source_version) REFERENCES requirement_text_revisions(requirement_id,version) ON DELETE CASCADE,
 CHECK ((source_id IS NULL AND source_version IS NULL AND span_start IS NULL AND span_end IS NULL)
     OR (source_id IS NOT NULL AND source_version IS NOT NULL AND span_start IS NOT NULL AND span_end IS NOT NULL AND span_start >= 0 AND span_end > span_start))
);
CREATE INDEX glossary_decision_project ON glossary_form_decisions(workspace,project_id,term_id);
CREATE TRIGGER project_active BEFORE INSERT OR UPDATE OR DELETE ON glossary_form_decisions
 FOR EACH ROW EXECUTE FUNCTION check_project_active();

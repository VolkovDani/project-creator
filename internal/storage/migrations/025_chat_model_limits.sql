CREATE TABLE chat_model_limits (
  model_id TEXT PRIMARY KEY,
  prompt_tokens INTEGER NOT NULL CHECK (prompt_tokens >= 0),
  response_tokens INTEGER NOT NULL CHECK (response_tokens >= 0)
);

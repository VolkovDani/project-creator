ALTER TABLE chat_model_limits
  ADD COLUMN thinking_token_budget INTEGER CHECK (thinking_token_budget >= 0);

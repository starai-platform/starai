UPDATE models
SET runtime_rule = runtime_rule #- '{capabilities,vision}',
    updated_at = now()
WHERE category = 'chat'
  AND (
    lower(code) = 'gpt-6-astra'
    OR lower(code) ~ '^gpt-6-astra-[0-9]'
    OR lower(COALESCE(new_api_model, '')) = 'gpt-6-astra'
    OR lower(COALESCE(new_api_model, '')) ~ '^gpt-6-astra-[0-9]'
  );

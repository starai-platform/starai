-- GPT 6 Astra accepts image input. Record the capability explicitly so chat
-- attaches image URLs instead of rejecting the model as vision-disabled.
UPDATE models
SET runtime_rule = jsonb_set(COALESCE(runtime_rule, '{}'::jsonb), '{capabilities,vision}', 'true'::jsonb, true),
    updated_at = now()
WHERE category = 'chat'
  AND (
    lower(code) = 'gpt-6-astra'
    OR lower(code) ~ '^gpt-6-astra-[0-9]'
    OR lower(COALESCE(new_api_model, '')) = 'gpt-6-astra'
    OR lower(COALESCE(new_api_model, '')) ~ '^gpt-6-astra-[0-9]'
  );

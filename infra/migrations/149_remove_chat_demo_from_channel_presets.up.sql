-- chat_demo_v1 is the original seed placeholder. Once that model is gone or
-- disabled it cannot be selected or called, but old channel presets still
-- store the code and make the admin counter look larger than the real list.

UPDATE model_channel_presets
SET model_codes = CASE jsonb_typeof(model_codes)
  WHEN 'array' THEN (
    SELECT COALESCE(jsonb_agg(item ORDER BY ord), '[]'::jsonb)
    FROM jsonb_array_elements(model_codes) WITH ORDINALITY AS listed(item, ord)
    WHERE item <> '"chat_demo_v1"'::jsonb
  )
  WHEN 'object' THEN jsonb_build_object(
    'answer', COALESCE((
      SELECT jsonb_agg(item ORDER BY ord)
      FROM jsonb_array_elements(COALESCE(model_codes->'answer', '[]'::jsonb)) WITH ORDINALITY AS listed(item, ord)
      WHERE item <> '"chat_demo_v1"'::jsonb
    ), '[]'::jsonb),
    'summary', COALESCE((
      SELECT jsonb_agg(item ORDER BY ord)
      FROM jsonb_array_elements(COALESCE(model_codes->'summary', '[]'::jsonb)) WITH ORDINALITY AS listed(item, ord)
      WHERE item <> '"chat_demo_v1"'::jsonb
    ), '[]'::jsonb)
  )
  ELSE model_codes
END,
updated_at = now()
WHERE model_codes::text LIKE '%chat_demo_v1%'
  AND NOT EXISTS (
    SELECT 1 FROM models
    WHERE code = 'chat_demo_v1' AND is_enabled = true AND category = 'chat'
  );

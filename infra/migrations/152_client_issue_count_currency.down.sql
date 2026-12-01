UPDATE models
SET runtime_rule = jsonb_set(COALESCE(runtime_rule, '{}'::jsonb), '{image,count_max}', '50'::jsonb, true),
    updated_at = now()
WHERE (
    code ILIKE 'gpt-image-2%'
    OR COALESCE(new_api_model, '') ILIKE 'gpt-image-2%'
  )
  AND code NOT ILIKE '%2.5%'
  AND code NOT ILIKE '%2-5%'
  AND COALESCE(new_api_model, '') NOT ILIKE '%2.5%'
  AND COALESCE(new_api_model, '') NOT ILIKE '%2-5%'
  AND (runtime_rule #>> '{image,count_max}') = '10';

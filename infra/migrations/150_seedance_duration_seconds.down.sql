UPDATE models
SET runtime_rule = jsonb_set(
      runtime_rule,
      '{upstream,map}',
      (COALESCE(runtime_rule #> '{upstream,map}', '{}'::jsonb) - 'duration')
    ),
    updated_at = now()
WHERE request_mode = 'video'
  AND (
    code ILIKE 'doubao-seedance%'
    OR new_api_model ILIKE 'doubao-seedance%'
  )
  AND runtime_rule #>> '{upstream,map,duration}' = 'seconds';

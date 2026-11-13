-- new-api's Doubao video route forwards top-level seconds into Ark duration.
-- The catalog field stays duration; only the upstream name changes.

UPDATE models
SET runtime_rule = jsonb_set(
      runtime_rule,
      '{upstream,map}',
      COALESCE(runtime_rule #> '{upstream,map}', '{}'::jsonb) || '{"duration":"seconds"}'::jsonb
    ),
    updated_at = now()
WHERE request_mode = 'video'
  AND (
    code ILIKE 'doubao-seedance%'
    OR new_api_model ILIKE 'doubao-seedance%'
  )
  AND COALESCE(runtime_rule #>> '{upstream,adapter}', '') NOT IN (
    'volcengine_seedance_2',
    'topenrouter_seedance_2',
    'dola_seedance_30s'
  );

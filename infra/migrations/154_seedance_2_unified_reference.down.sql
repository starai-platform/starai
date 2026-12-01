UPDATE models
SET runtime_rule = jsonb_set(runtime_rule, '{video,upload_profile}', '"single_ref"'::jsonb),
    updated_at = now()
WHERE request_mode = 'video'
  AND (
    code ILIKE 'doubao-seedance-2%'
    OR new_api_model ILIKE 'doubao-seedance-2%'
  )
  AND runtime_rule #>> '{video,upload_profile}' = 'seedance_2'
  AND COALESCE(runtime_rule #>> '{upstream,adapter}', '') <> 'zex_video';

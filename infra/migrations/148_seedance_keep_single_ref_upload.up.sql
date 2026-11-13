-- Keep the original single-reference uploader. Only the image budget changes.
-- seedance_2 hides that uploader unless a generation mode is selected, and these
-- live rows do not have a generation_mode field.

UPDATE models
SET runtime_rule = jsonb_set(runtime_rule, '{video,upload_profile}', '"single_ref"'::jsonb),
    updated_at = now()
WHERE request_mode = 'video'
  AND (
    code ILIKE 'doubao-seedance%'
    OR new_api_model ILIKE 'doubao-seedance%'
  )
  AND runtime_rule #>> '{video,upload_profile}' = 'seedance_2'
  AND runtime_rule #>> '{video,max_reference_images}' = '9'
  AND runtime_rule #>> '{video,max_reference_total}' = '9';

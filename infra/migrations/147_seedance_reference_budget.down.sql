-- Restore the single-reference cap when this migration's budget is still intact.

UPDATE models
SET runtime_rule = jsonb_set(
      jsonb_set(
        jsonb_set(
          runtime_rule #- '{video,max_reference_total}',
          '{video,upload_profile}',
          '"single_ref"'::jsonb
        ),
        '{video,max_reference_images}',
        '1'::jsonb
      ),
      '{video,reference_images,max}',
      '4'::jsonb
    ),
    updated_at = now()
WHERE request_mode = 'video'
  AND (
    code ILIKE 'doubao-seedance%'
    OR new_api_model ILIKE 'doubao-seedance%'
  )
  AND runtime_rule #>> '{video,upload_profile}' = 'seedance_2'
  AND runtime_rule #>> '{video,max_reference_images}' = '9'
  AND runtime_rule #>> '{video,max_reference_total}' = '9';

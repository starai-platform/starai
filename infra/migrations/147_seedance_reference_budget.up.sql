-- Match the live Doubao Seedance 2.x records to the model's real reference budget:
-- 9 images, 3 videos, 3 audios, and 9 materials in total.

UPDATE models
SET runtime_rule = jsonb_set(
      jsonb_set(
        jsonb_set(
          jsonb_set(
            jsonb_set(
              jsonb_set(
                runtime_rule,
                '{video,upload_profile}',
                '"seedance_2"'::jsonb
              ),
              '{video,max_reference_images}',
              '9'::jsonb
            ),
            '{video,reference_images,max}',
            '9'::jsonb
          ),
          '{video,reference_videos,max}',
          '3'::jsonb
        ),
        '{video,reference_audios,max}',
        '3'::jsonb
      ),
      '{video,max_reference_total}',
      '9'::jsonb
    ),
    updated_at = now()
WHERE request_mode = 'video'
  AND (
    code ILIKE 'doubao-seedance%'
    OR new_api_model ILIKE 'doubao-seedance%'
  )
  AND COALESCE(runtime_rule #>> '{video,upload_profile}', 'single_ref') = 'single_ref'
  AND COALESCE(runtime_rule #>> '{video,max_reference_images}', '1') = '1';

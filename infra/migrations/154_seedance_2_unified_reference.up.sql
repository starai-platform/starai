-- Migration 148 put Doubao Seedance rows back on the single-image uploader
-- because seedance_2 hides uploads until a generation mode exists. The workbench
-- now collapses image, video, and audio combinations into one reference entry,
-- so these 2.0 and 2.5 rows need that profile and the combination modes.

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
              to_jsonb(GREATEST(COALESCE((runtime_rule #>> '{video,max_reference_images}')::int, 0), 9))
            ),
            '{video,max_reference_total}',
            to_jsonb(GREATEST(COALESCE((runtime_rule #>> '{video,max_reference_total}')::int, 0), 9))
          ),
          '{video,reference_images}',
          jsonb_build_object(
            'key', COALESCE(runtime_rule #>> '{video,reference_images,key}', 'reference_images'),
            'max', GREATEST(COALESCE((runtime_rule #>> '{video,reference_images,max}')::int, 0), 9)
          )
        ),
        '{video,reference_videos}',
        jsonb_build_object(
          'key', COALESCE(runtime_rule #>> '{video,reference_videos,key}', 'reference_videos'),
          'max', GREATEST(COALESCE((runtime_rule #>> '{video,reference_videos,max}')::int, 0), 3)
        )
      ),
      '{video,reference_audios}',
      jsonb_build_object(
        'key', COALESCE(runtime_rule #>> '{video,reference_audios,key}', 'reference_audios'),
        'max', GREATEST(COALESCE((runtime_rule #>> '{video,reference_audios,max}')::int, 0), 3)
      )
    ),
    input_schema = jsonb_set(
      input_schema,
      '{properties,generation_mode}',
      COALESCE(input_schema #> '{properties,generation_mode}', '{}'::jsonb) || jsonb_build_object(
        'type', 'string',
        'title', COALESCE(input_schema #>> '{properties,generation_mode,title}', '素材组合'),
        'x-widget', COALESCE(input_schema #>> '{properties,generation_mode,x-widget}', 'option_menu'),
        'x-icon', COALESCE(input_schema #>> '{properties,generation_mode,x-icon}', 'layers'),
        'x-order', COALESCE((input_schema #>> '{properties,generation_mode,x-order}')::int, 0),
        'default', COALESCE(input_schema #>> '{properties,generation_mode,default}', 'image_video_audio'),
        'enum', (
          SELECT jsonb_agg(value ORDER BY ord)
          FROM (
            SELECT value, MIN(ord) AS ord
            FROM (
              SELECT value, ord
              FROM jsonb_array_elements_text(COALESCE(input_schema #> '{properties,generation_mode,enum}', '[]'::jsonb))
                WITH ORDINALITY AS existing(value, ord)
              UNION ALL
              SELECT value, 100 + ord
              FROM jsonb_array_elements_text('["text","image","video","audio","image_audio","image_video","video_audio","image_video_audio"]'::jsonb)
                WITH ORDINALITY AS required(value, ord)
              WHERE NOT COALESCE(input_schema #> '{properties,generation_mode,enum}', '[]'::jsonb) ? value
            ) AS combined
            GROUP BY value
          ) AS ordered
        )
      )
    ),
    default_params = COALESCE(default_params, '{}'::jsonb) || jsonb_build_object(
      'generation_mode', COALESCE(NULLIF(default_params ->> 'generation_mode', ''), 'image_video_audio')
    ),
    updated_at = now()
WHERE request_mode = 'video'
  AND (
    code ILIKE 'doubao-seedance-2%'
    OR new_api_model ILIKE 'doubao-seedance-2%'
  )
  AND COALESCE(runtime_rule #>> '{upstream,adapter}', '') <> 'zex_video';

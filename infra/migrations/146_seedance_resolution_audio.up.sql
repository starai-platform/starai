-- Add the Seedance controls that the new-api experience catalog already exposes.
-- Fast and Mini: 480p/720p. Seedance 2.5: through 1080p. Seedance 2.0: through 4k.
-- Other Seedance rows use 480p/720p/1080p. Seedance 1.0 has no audio switch.

UPDATE models
SET input_schema = jsonb_set(
      CASE
        WHEN code ILIKE 'doubao-seedance-1-0%' OR new_api_model ILIKE 'doubao-seedance-1-0%'
          THEN input_schema
        ELSE jsonb_set(
          input_schema,
          '{properties,generate_audio}',
          '{"type":"boolean","title":"生成音频","default":true,"x-order":5,"x-widget":"boolean_toggle","x-icon":"music"}'::jsonb
        )
      END,
      '{properties,resolution}',
      CASE
        WHEN code ILIKE 'doubao-seedance%fast%' OR code ILIKE 'doubao-seedance%mini%'
          OR new_api_model ILIKE 'doubao-seedance%fast%' OR new_api_model ILIKE 'doubao-seedance%mini%'
          THEN '{"type":"string","title":"分辨率","enum":["480p","720p"],"default":"720p","x-order":4,"x-widget":"option_menu","x-icon":"sparkles"}'::jsonb
        WHEN code ILIKE 'doubao-seedance-2-5%' OR code ILIKE 'doubao-seedance-2.5%'
          OR new_api_model ILIKE 'doubao-seedance-2-5%' OR new_api_model ILIKE 'doubao-seedance-2.5%'
          THEN '{"type":"string","title":"分辨率","enum":["480p","720p","1080p"],"default":"720p","x-order":4,"x-widget":"option_menu","x-icon":"sparkles"}'::jsonb
        WHEN code ILIKE 'doubao-seedance-2-0%' OR code ILIKE 'doubao-seedance-2.0%'
          OR new_api_model ILIKE 'doubao-seedance-2-0%' OR new_api_model ILIKE 'doubao-seedance-2.0%'
          THEN '{"type":"string","title":"分辨率","enum":["480p","720p","1080p","4k"],"default":"720p","x-order":4,"x-widget":"option_menu","x-icon":"sparkles"}'::jsonb
        ELSE '{"type":"string","title":"分辨率","enum":["480p","720p","1080p"],"default":"720p","x-order":4,"x-widget":"option_menu","x-icon":"sparkles"}'::jsonb
      END
    ),
    default_params = COALESCE(default_params, '{}'::jsonb)
      || '{"resolution":"720p"}'::jsonb
      || CASE
        WHEN code ILIKE 'doubao-seedance-1-0%' OR new_api_model ILIKE 'doubao-seedance-1-0%'
          THEN '{}'::jsonb
        ELSE '{"generate_audio":true}'::jsonb
      END,
    runtime_rule = jsonb_set(
      jsonb_set(
        runtime_rule,
        '{upstream,include}',
        (
          SELECT COALESCE(jsonb_agg(item ORDER BY ord), '[]'::jsonb)
          FROM (
            SELECT item, ord
            FROM jsonb_array_elements_text(COALESCE(runtime_rule #> '{upstream,include}', '[]'::jsonb))
              WITH ORDINALITY AS listed(item, ord)
            WHERE item NOT IN ('resolution', 'generate_audio')
            UNION ALL
            SELECT 'resolution', 1000
            UNION ALL
            SELECT 'generate_audio', 1001
            WHERE NOT (code ILIKE 'doubao-seedance-1-0%' OR new_api_model ILIKE 'doubao-seedance-1-0%')
          ) AS next_include
        )
      ),
      '{upstream,map}',
      COALESCE(runtime_rule #> '{upstream,map}', '{}'::jsonb)
        || '{"resolution":"metadata.resolution"}'::jsonb
        || CASE
          WHEN code ILIKE 'doubao-seedance-1-0%' OR new_api_model ILIKE 'doubao-seedance-1-0%'
            THEN '{}'::jsonb
          ELSE '{"generate_audio":"metadata.generate_audio"}'::jsonb
        END
    ),
    updated_at = now()
WHERE request_mode = 'video'
  AND (
    code ILIKE 'doubao-seedance%'
    OR new_api_model ILIKE 'doubao-seedance%'
  )
  AND input_schema #> '{properties,resolution,enum}' IS NULL;

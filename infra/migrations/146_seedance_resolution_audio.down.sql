-- Remove only the resolution and audio controls added for the Seedance catalog.

UPDATE models
SET input_schema = (input_schema #- '{properties,resolution}') #- '{properties,generate_audio}',
    default_params = (COALESCE(default_params, '{}'::jsonb) - 'resolution') - 'generate_audio',
    runtime_rule = jsonb_set(
      runtime_rule #- '{upstream,map,resolution}' #- '{upstream,map,generate_audio}',
      '{upstream,include}',
      (
        SELECT COALESCE(jsonb_agg(item ORDER BY ord), '[]'::jsonb)
        FROM jsonb_array_elements_text(COALESCE(runtime_rule #> '{upstream,include}', '[]'::jsonb))
          WITH ORDINALITY AS listed(item, ord)
        WHERE item NOT IN ('resolution', 'generate_audio')
      )
    ),
    updated_at = now()
WHERE request_mode = 'video'
  AND (
    code ILIKE 'doubao-seedance%'
    OR new_api_model ILIKE 'doubao-seedance%'
  )
  AND input_schema #> '{properties,resolution,enum}' IN (
    '["480p","720p"]'::jsonb,
    '["480p","720p","1080p"]'::jsonb,
    '["480p","720p","1080p","4k"]'::jsonb
  );

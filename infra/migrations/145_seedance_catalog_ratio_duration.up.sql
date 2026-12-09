-- Replace the copied Sora menu on doubao-seedance video models.
-- Duration is the plugin window, one second at a time: 4-15,
-- or 4-30 for Seedance 2.5. Ratios stay 1:1, 16:9, 9:16, 4:3, 3:4.
-- Other families are left unchanged.

UPDATE models
SET input_schema = jsonb_set(
      jsonb_set(
        input_schema #- '{properties,orientation}',
        '{properties,duration}',
        CASE
          WHEN code ILIKE 'doubao-seedance-2.5%'
            OR code ILIKE 'doubao-seedance-2-5%'
            OR new_api_model ILIKE 'doubao-seedance-2.5%'
            OR new_api_model ILIKE 'doubao-seedance-2-5%'
          THEN '{"type":"integer","title":"视频时长","minimum":4,"maximum":30,"multipleOf":1,"default":5,"x-order":2,"x-widget":"slider","x-icon":"clock"}'::jsonb
          ELSE '{"type":"integer","title":"视频时长","minimum":4,"maximum":15,"multipleOf":1,"default":5,"x-order":2,"x-widget":"slider","x-icon":"clock"}'::jsonb
        END
      ),
      '{properties,ratio}',
      '{"type":"string","title":"视频比例","enum":["1:1","16:9","9:16","4:3","3:4"],"default":"16:9","x-order":3,"x-widget":"option_menu","x-icon":"ratio"}'::jsonb
    ),
    default_params = (COALESCE(default_params, '{}'::jsonb) - 'orientation') || '{"duration":5,"ratio":"16:9"}'::jsonb,
    runtime_rule = jsonb_set(
      jsonb_set(
        runtime_rule,
        '{upstream,include}',
        (
          SELECT CASE
            WHEN fixed ? 'ratio' THEN fixed
            ELSE fixed || '["ratio"]'::jsonb
          END
          FROM (
            SELECT COALESCE(
              jsonb_agg(
                CASE WHEN item = 'orientation' THEN 'ratio' ELSE item END
                ORDER BY ord
              ),
              '["duration","ratio"]'::jsonb
            ) AS fixed
            FROM jsonb_array_elements_text(COALESCE(runtime_rule #> '{upstream,include}', '[]'::jsonb))
              WITH ORDINALITY AS listed(item, ord)
          ) AS rewritten
        )
      ),
      '{upstream,map}',
      COALESCE(runtime_rule #> '{upstream,map}', '{}'::jsonb) || '{"ratio":"aspect_ratio"}'::jsonb
    ),
    updated_at = now()
WHERE request_mode = 'video'
  AND (
    code ILIKE 'doubao-seedance%'
    OR new_api_model ILIKE 'doubao-seedance%'
  )
  AND input_schema #> '{properties,duration,enum}' = '["4s","8s","12s"]'::jsonb
  AND input_schema #> '{properties,orientation,enum}' = '["portrait","landscape"]'::jsonb;

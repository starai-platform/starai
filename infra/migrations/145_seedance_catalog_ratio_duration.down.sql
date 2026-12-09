-- Restore the previous Sora-shaped menu only when this migration's enums are still intact.

UPDATE models
SET input_schema = jsonb_set(
      jsonb_set(
        input_schema #- '{properties,ratio}',
        '{properties,duration}',
        '{"type":"string","title":"视频时长","enum":["4s","8s","12s"],"default":"4s","x-order":2,"x-widget":"option_menu","x-icon":"clock"}'::jsonb
      ),
      '{properties,orientation}',
      '{"type":"string","title":"画面方向","enum":["portrait","landscape"],"enumLabels":{"landscape":"横屏","portrait":"竖屏"},"default":"portrait","x-order":3,"x-widget":"option_menu","x-icon":"ratio"}'::jsonb
    ),
    default_params = (COALESCE(default_params, '{}'::jsonb) - 'ratio') || '{"duration":"4s","orientation":"portrait"}'::jsonb,
    runtime_rule = jsonb_set(
      runtime_rule #- '{upstream,map,ratio}',
      '{upstream,include}',
      (
        SELECT COALESCE(
          jsonb_agg(CASE WHEN item = 'ratio' THEN 'orientation' ELSE item END ORDER BY ord),
          '["duration","orientation"]'::jsonb
        )
        FROM jsonb_array_elements_text(COALESCE(runtime_rule #> '{upstream,include}', '[]'::jsonb))
          WITH ORDINALITY AS listed(item, ord)
      )
    ),
    updated_at = now()
WHERE request_mode = 'video'
  AND (
    code ILIKE 'doubao-seedance%'
    OR new_api_model ILIKE 'doubao-seedance%'
  )
  AND input_schema #>> '{properties,duration,minimum}' = '4'
  AND input_schema #>> '{properties,duration,maximum}' IN ('15', '30')
  AND input_schema #> '{properties,ratio,enum}' = '["1:1","16:9","9:16","4:3","3:4"]'::jsonb;

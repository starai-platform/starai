-- GPT Image 2 accepts at most 10 images. Other image models keep their own cap.
UPDATE models
SET runtime_rule = jsonb_set(COALESCE(runtime_rule, '{}'::jsonb), '{image,count_max}', '10'::jsonb, true),
    updated_at = now()
WHERE (
    code ILIKE 'gpt-image-2%'
    OR COALESCE(new_api_model, '') ILIKE 'gpt-image-2%'
  )
  AND code NOT ILIKE '%2.5%'
  AND code NOT ILIKE '%2-5%'
  AND COALESCE(new_api_model, '') NOT ILIKE '%2.5%'
  AND COALESCE(new_api_model, '') NOT ILIKE '%2-5%'
  AND COALESCE((runtime_rule #>> '{image,count_max}')::int, 50) > 10;

-- POINT is a ledger unit, not a currency symbol on per-token prices.
UPDATE models
SET price_rule = jsonb_set(price_rule, '{currency}', '"¥"'::jsonb),
    updated_at = now()
WHERE upper(COALESCE(price_rule->>'currency', '')) = 'POINT';

-- Seedance 2.5 rows that still lack ratio or duration get the catalog fields.
UPDATE models
SET input_schema = jsonb_set(
      jsonb_set(
        COALESCE(input_schema, '{"type":"object","properties":{}}'::jsonb),
        '{properties,duration}',
        COALESCE(input_schema #> '{properties,duration}', '{"type":"integer","title":"视频时长","minimum":4,"maximum":30,"multipleOf":1,"default":5}'::jsonb),
        true
      ),
      '{properties,ratio}',
      COALESCE(input_schema #> '{properties,ratio}', '{"type":"string","title":"视频比例","enum":["1:1","16:9","9:16","4:3","3:4"],"default":"16:9"}'::jsonb),
      true
    ),
    updated_at = now()
WHERE (
    code ILIKE '%seedance%2.5%'
    OR code ILIKE '%seedance-2-5%'
    OR COALESCE(new_api_model, '') ILIKE '%seedance%2.5%'
    OR COALESCE(new_api_model, '') ILIKE '%seedance-2-5%'
  )
  AND (
    input_schema #> '{properties,duration}' IS NULL
    OR input_schema #> '{properties,ratio}' IS NULL
  );

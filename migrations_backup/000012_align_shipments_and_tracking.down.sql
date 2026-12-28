DROP TABLE IF EXISTS shipment_tracking_events;
DROP TABLE IF EXISTS shipment_items;

DROP TRIGGER IF EXISTS shipments_updated_at ON shipments;
DROP INDEX IF EXISTS idx_shipments_is_reverse;
DROP INDEX IF EXISTS idx_shipments_status;
DROP INDEX IF EXISTS idx_shipments_external_shipment_id;
DROP INDEX IF EXISTS idx_shipments_external_order_id;
DROP INDEX IF EXISTS idx_shipments_provider;
DROP INDEX IF EXISTS idx_shipments_warehouse_id;
DROP INDEX IF EXISTS ux_shipments_awb_code;

ALTER TABLE shipments DROP CONSTRAINT IF EXISTS fk_shipments_warehouse;
ALTER TABLE shipments DROP CONSTRAINT IF EXISTS chk_shipments_status;
ALTER TABLE shipments
    DROP COLUMN IF EXISTS updated_at,
    DROP COLUMN IF EXISTS provider_metadata,
    DROP COLUMN IF EXISTS picked_up_at,
    DROP COLUMN IF EXISTS estimated_delivery,
    DROP COLUMN IF EXISTS is_reverse,
    DROP COLUMN IF EXISTS cod_amount,
    DROP COLUMN IF EXISTS shipping_cost,
    DROP COLUMN IF EXISTS height_cm,
    DROP COLUMN IF EXISTS breadth_cm,
    DROP COLUMN IF EXISTS length_cm,
    DROP COLUMN IF EXISTS weight_grams,
    DROP COLUMN IF EXISTS manifest_url,
    DROP COLUMN IF EXISTS label_url,
    DROP COLUMN IF EXISTS tracking_url,
    DROP COLUMN IF EXISTS awb_code,
    DROP COLUMN IF EXISTS external_shipment_id,
    DROP COLUMN IF EXISTS external_order_id,
    DROP COLUMN IF EXISTS courier_company_id,
    DROP COLUMN IF EXISTS provider,
    DROP COLUMN IF EXISTS warehouse_id;

ALTER TABLE shipments ALTER COLUMN status DROP DEFAULT;
ALTER TABLE shipments
    ALTER COLUMN status TYPE shipment_status
    USING status::shipment_status;
ALTER TABLE shipments ALTER COLUMN status SET DEFAULT 'pending'::shipment_status;

ALTER TABLE shipments DROP CONSTRAINT IF EXISTS fk_shipment_order;
ALTER TABLE shipments
    ADD CONSTRAINT fk_shipment_order FOREIGN KEY (order_id) REFERENCES orders(id) ON DELETE CASCADE;
ALTER TABLE shipments DROP CONSTRAINT IF EXISTS fk_shipment_address;
ALTER TABLE shipments
    ADD CONSTRAINT fk_shipment_address FOREIGN KEY (address_id) REFERENCES user_addresses(id);
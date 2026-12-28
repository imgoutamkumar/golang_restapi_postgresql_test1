-- 1. Shipments: 3PL Shiprocket fields, dimensions, BIGINT paise, 11-state status
ALTER TABLE shipments ALTER COLUMN address_id DROP NOT NULL;
ALTER TABLE shipments DROP CONSTRAINT IF EXISTS fk_shipment_address;
ALTER TABLE shipments
    ADD CONSTRAINT fk_shipment_address FOREIGN KEY (address_id) REFERENCES user_addresses(id) ON DELETE SET NULL;

ALTER TABLE shipments DROP CONSTRAINT IF EXISTS fk_shipment_order;
ALTER TABLE shipments
    ADD CONSTRAINT fk_shipment_order FOREIGN KEY (order_id) REFERENCES orders(id) ON DELETE RESTRICT;

ALTER TABLE shipments ALTER COLUMN status DROP DEFAULT;
ALTER TABLE shipments ALTER COLUMN status TYPE VARCHAR(30) USING status::TEXT;
ALTER TABLE shipments ALTER COLUMN status SET DEFAULT 'pending';

ALTER TABLE shipments DROP CONSTRAINT IF EXISTS chk_shipments_status;
ALTER TABLE shipments
    ADD CONSTRAINT chk_shipments_status
    CHECK (status IN (
        'pending', 'label_generated', 'pickup_scheduled', 'picked_up',
        'in_transit', 'out_for_delivery', 'delivered',
        'ndr', 'rto_initiated', 'rto_delivered', 'cancelled'
    ));

ALTER TABLE shipments
    ADD COLUMN IF NOT EXISTS warehouse_id UUID NOT NULL,
    ADD COLUMN IF NOT EXISTS provider VARCHAR(50) NOT NULL DEFAULT 'shiprocket',
    ADD COLUMN IF NOT EXISTS courier_company_id VARCHAR(50),
    ADD COLUMN IF NOT EXISTS external_order_id VARCHAR(100),
    ADD COLUMN IF NOT EXISTS external_shipment_id VARCHAR(100),
    ADD COLUMN IF NOT EXISTS awb_code VARCHAR(100),
    ADD COLUMN IF NOT EXISTS tracking_url TEXT,
    ADD COLUMN IF NOT EXISTS label_url TEXT,
    ADD COLUMN IF NOT EXISTS manifest_url TEXT,
    ADD COLUMN IF NOT EXISTS weight_grams INT NOT NULL DEFAULT 0 CHECK (weight_grams >= 0),
    ADD COLUMN IF NOT EXISTS length_cm NUMERIC(8, 2) NOT NULL DEFAULT 0 CHECK (length_cm >= 0),
    ADD COLUMN IF NOT EXISTS breadth_cm NUMERIC(8, 2) NOT NULL DEFAULT 0 CHECK (breadth_cm >= 0),
    ADD COLUMN IF NOT EXISTS height_cm NUMERIC(8, 2) NOT NULL DEFAULT 0 CHECK (height_cm >= 0),
    ADD COLUMN IF NOT EXISTS shipping_cost BIGINT NOT NULL DEFAULT 0 CHECK (shipping_cost >= 0),
    ADD COLUMN IF NOT EXISTS cod_amount BIGINT NOT NULL DEFAULT 0 CHECK (cod_amount >= 0),
    ADD COLUMN IF NOT EXISTS is_reverse BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS estimated_delivery TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS picked_up_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS provider_metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    ADD COLUMN IF NOT EXISTS updated_at TIMESTAMPTZ NOT NULL DEFAULT now();

ALTER TABLE shipments DROP CONSTRAINT IF EXISTS fk_shipments_warehouse;
ALTER TABLE shipments
    ADD CONSTRAINT fk_shipments_warehouse FOREIGN KEY (warehouse_id) REFERENCES warehouses(id) ON DELETE RESTRICT;

CREATE UNIQUE INDEX IF NOT EXISTS ux_shipments_awb_code
    ON shipments (awb_code)
    WHERE awb_code IS NOT NULL AND awb_code <> '';

CREATE INDEX IF NOT EXISTS idx_shipments_warehouse_id ON shipments (warehouse_id);
CREATE INDEX IF NOT EXISTS idx_shipments_provider ON shipments (provider);
CREATE INDEX IF NOT EXISTS idx_shipments_external_order_id ON shipments (external_order_id);
CREATE INDEX IF NOT EXISTS idx_shipments_external_shipment_id ON shipments (external_shipment_id);
CREATE INDEX IF NOT EXISTS idx_shipments_status ON shipments (status);
CREATE INDEX IF NOT EXISTS idx_shipments_is_reverse ON shipments (is_reverse);

DROP TRIGGER IF EXISTS shipments_updated_at ON shipments;
CREATE TRIGGER shipments_updated_at
    BEFORE UPDATE ON shipments
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- 2. Shipment items (supports multi-warehouse split shipments)
CREATE TABLE IF NOT EXISTS shipment_items (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    shipment_id UUID NOT NULL,
    order_item_id UUID NOT NULL,
    quantity INT NOT NULL CHECK (quantity > 0),
    CONSTRAINT uq_shipment_order_item UNIQUE (shipment_id, order_item_id),
    CONSTRAINT fk_shipment_items_shipment FOREIGN KEY (shipment_id) REFERENCES shipments(id) ON DELETE CASCADE,
    CONSTRAINT fk_shipment_items_order_item FOREIGN KEY (order_item_id) REFERENCES order_items(id) ON DELETE RESTRICT
);

CREATE INDEX IF NOT EXISTS idx_shipment_items_order_item_id ON shipment_items (order_item_id);

-- 3. Shipment tracking events (populated by Shiprocket webhooks)
CREATE TABLE IF NOT EXISTS shipment_tracking_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    shipment_id UUID NOT NULL,
    status VARCHAR(100) NOT NULL,
    activity TEXT NOT NULL,
    location VARCHAR(150),
    event_time TIMESTAMPTZ NOT NULL,
    raw_payload JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT fk_tracking_events_shipment FOREIGN KEY (shipment_id) REFERENCES shipments(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_tracking_events_shipment_id ON shipment_tracking_events (shipment_id);
CREATE INDEX IF NOT EXISTS idx_tracking_events_event_time ON shipment_tracking_events (event_time);
CREATE INDEX IF NOT EXISTS idx_tracking_events_shipment_time
    ON shipment_tracking_events (shipment_id, event_time DESC);
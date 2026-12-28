-- 1. Warehouse Pickup Manifests (batch courier handover / collect parcel from warehouse)
CREATE TABLE IF NOT EXISTS pickup_manifests (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    warehouse_id UUID NOT NULL,
    manifest_number VARCHAR(50) NOT NULL UNIQUE,
    provider VARCHAR(50) NOT NULL DEFAULT 'shiprocket',
    provider_manifest_id VARCHAR(100),
    courier_company_id VARCHAR(50),
    courier_name VARCHAR(100),
    scheduled_date DATE NOT NULL,
    pickup_slot VARCHAR(50),                       -- e.g. '10:00-13:00'
    status VARCHAR(25) NOT NULL DEFAULT 'draft' CHECK (status IN (
        'draft', 'scheduled', 'rider_arrived', 'handed_over', 'cancelled'
    )),
    parcel_count INT NOT NULL DEFAULT 0 CHECK (parcel_count >= 0),
    total_weight_grams INT NOT NULL DEFAULT 0 CHECK (total_weight_grams >= 0),
    rider_name VARCHAR(100),
    rider_phone_masked VARCHAR(30),
    rider_phone_encrypted TEXT,                    -- AES-256-GCM ciphertext
    handover_otp_hash VARCHAR(255),
    manifest_url TEXT,
    signed_manifest_url TEXT,
    handed_over_by UUID,
    handed_over_at TIMESTAMPTZ,
    notes TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT fk_manifests_warehouse FOREIGN KEY (warehouse_id) REFERENCES warehouses(id) ON DELETE RESTRICT,
    CONSTRAINT fk_manifests_handed_over_by FOREIGN KEY (handed_over_by) REFERENCES users(id) ON DELETE RESTRICT
);

CREATE INDEX IF NOT EXISTS idx_manifests_warehouse_date
    ON pickup_manifests (warehouse_id, scheduled_date DESC);
CREATE INDEX IF NOT EXISTS idx_manifests_status ON pickup_manifests (status);

DROP TRIGGER IF EXISTS pickup_manifests_updated_at ON pickup_manifests;
CREATE TRIGGER pickup_manifests_updated_at
    BEFORE UPDATE ON pickup_manifests FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- 2. Shipments (exact match for models.Shipment + optional manifest/POD/pickup columns)
CREATE TABLE IF NOT EXISTS shipments (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id UUID NOT NULL,
    warehouse_id UUID NOT NULL,
    manifest_id UUID,                              -- Links to courier pickup batch
    fulfillment_mode VARCHAR(20) NOT NULL DEFAULT 'delivery'
        CHECK (fulfillment_mode IN ('delivery', 'warehouse_pickup')),
    provider VARCHAR(50) NOT NULL DEFAULT 'shiprocket',
    courier_company_id VARCHAR(50),
    courier_name VARCHAR(100),
    external_order_id VARCHAR(100),
    external_shipment_id VARCHAR(100),
    awb_code VARCHAR(100),
    tracking_url TEXT,
    label_url TEXT,
    manifest_url TEXT,
    weight_grams INT NOT NULL CHECK (weight_grams >= 0),
    length_cm NUMERIC(8, 2) NOT NULL CHECK (length_cm >= 0),
    breadth_cm NUMERIC(8, 2) NOT NULL CHECK (breadth_cm >= 0),
    height_cm NUMERIC(8, 2) NOT NULL CHECK (height_cm >= 0),
    shipping_cost BIGINT NOT NULL DEFAULT 0 CHECK (shipping_cost >= 0),
    cod_amount BIGINT NOT NULL DEFAULT 0 CHECK (cod_amount >= 0),
    status VARCHAR(30) NOT NULL DEFAULT 'pending' CHECK (status IN (
        'pending', 'label_generated', 'pickup_scheduled', 'picked_up',
        'in_transit', 'out_for_delivery', 'delivered',
        'ndr', 'rto_initiated', 'rto_delivered', 'cancelled'
    )),
    is_reverse BOOLEAN NOT NULL DEFAULT false,
    packed_by UUID,
    packed_at TIMESTAMPTZ,
    delivery_otp_hash VARCHAR(255),                -- High-value / COD / self-pickup OTP
    pod_url TEXT,                                  -- Proof of delivery image / signature
    delivered_to_name VARCHAR(100),
    delivery_verified_at TIMESTAMPTZ,
    estimated_delivery TIMESTAMPTZ,
    picked_up_at TIMESTAMPTZ,
    delivered_at TIMESTAMPTZ,
    provider_metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT fk_shipments_order FOREIGN KEY (order_id) REFERENCES orders(id) ON DELETE RESTRICT,
    CONSTRAINT fk_shipments_warehouse FOREIGN KEY (warehouse_id) REFERENCES warehouses(id) ON DELETE RESTRICT,
    CONSTRAINT fk_shipments_manifest FOREIGN KEY (manifest_id) REFERENCES pickup_manifests(id) ON DELETE SET NULL,
    CONSTRAINT fk_shipments_packed_by FOREIGN KEY (packed_by) REFERENCES users(id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX IF NOT EXISTS ux_shipments_awb_code
    ON shipments (awb_code) WHERE awb_code IS NOT NULL AND awb_code <> '';
CREATE INDEX IF NOT EXISTS idx_shipments_order_id ON shipments (order_id);
CREATE INDEX IF NOT EXISTS idx_shipments_warehouse_id ON shipments (warehouse_id);
CREATE INDEX IF NOT EXISTS idx_shipments_manifest_id ON shipments (manifest_id);
CREATE INDEX IF NOT EXISTS idx_shipments_provider ON shipments (provider);
CREATE INDEX IF NOT EXISTS idx_shipments_external_order_id ON shipments (external_order_id);
CREATE INDEX IF NOT EXISTS idx_shipments_external_shipment_id ON shipments (external_shipment_id);
CREATE INDEX IF NOT EXISTS idx_shipments_status ON shipments (status);
CREATE INDEX IF NOT EXISTS idx_shipments_is_reverse ON shipments (is_reverse);

DROP TRIGGER IF EXISTS shipments_updated_at ON shipments;
CREATE TRIGGER shipments_updated_at
    BEFORE UPDATE ON shipments FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- 3. Shipment items (supports multi-warehouse split shipments)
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

-- 4. Tracking timeline events (populated by Shiprocket webhooks)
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

CREATE INDEX IF NOT EXISTS idx_tracking_events_shipment_time
    ON shipment_tracking_events (shipment_id, event_time DESC);

-- 5. NDR (Non-Delivery Report) attempts & customer reattempt / RTO workflow
CREATE TABLE IF NOT EXISTS ndr_cases (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    shipment_id UUID NOT NULL,
    attempt_number SMALLINT NOT NULL CHECK (attempt_number > 0),
    reason_code VARCHAR(50),
    reason_description TEXT NOT NULL,
    action_taken VARCHAR(30) NOT NULL DEFAULT 'pending' CHECK (action_taken IN (
        'pending', 'reattempt', 'address_updated', 'phone_updated', 'rto_approved'
    )),
    rescheduled_date DATE,
    customer_response TEXT,
    raw_payload JSONB NOT NULL DEFAULT '{}'::jsonb,
    resolved_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT fk_ndr_cases_shipment FOREIGN KEY (shipment_id) REFERENCES shipments(id) ON DELETE RESTRICT
);

CREATE INDEX IF NOT EXISTS idx_ndr_cases_shipment_id ON ndr_cases (shipment_id);
CREATE INDEX IF NOT EXISTS idx_ndr_cases_pending ON ndr_cases (action_taken) WHERE resolved_at IS NULL;

DROP TRIGGER IF EXISTS ndr_cases_updated_at ON ndr_cases;
CREATE TRIGGER ndr_cases_updated_at
    BEFORE UPDATE ON ndr_cases FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- 6. COD remittance reconciliation (courier cash payouts)
CREATE TABLE IF NOT EXISTS cod_remittances (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    provider VARCHAR(50) NOT NULL DEFAULT 'shiprocket',
    remittance_ref VARCHAR(100) NOT NULL UNIQUE,
    shipment_id UUID NOT NULL,
    order_id UUID NOT NULL,
    cod_collected BIGINT NOT NULL CHECK (cod_collected >= 0),
    courier_fee BIGINT NOT NULL DEFAULT 0 CHECK (courier_fee >= 0),
    net_remitted BIGINT NOT NULL CHECK (net_remitted >= 0),
    status VARCHAR(20) NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'remitted', 'disputed')),
    remitted_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT fk_cod_rem_shipment FOREIGN KEY (shipment_id) REFERENCES shipments(id) ON DELETE RESTRICT,
    CONSTRAINT fk_cod_rem_order FOREIGN KEY (order_id) REFERENCES orders(id) ON DELETE RESTRICT
);

CREATE INDEX IF NOT EXISTS idx_cod_rem_order_id ON cod_remittances (order_id);
CREATE INDEX IF NOT EXISTS idx_cod_rem_status ON cod_remittances (status);
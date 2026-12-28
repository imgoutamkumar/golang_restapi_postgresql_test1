-- 1. Warehouses (exact match for models.Warehouse + optional dispatch cutoff/pickup flags)
CREATE TABLE IF NOT EXISTS warehouses (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    code VARCHAR(30) NOT NULL,
    name VARCHAR(150) NOT NULL,
    shiprocket_pickup_location VARCHAR(100),
    contact_name VARCHAR(100) NOT NULL,
    contact_phone VARCHAR(20) NOT NULL,
    contact_email VARCHAR(100),
    address_line1 VARCHAR(255) NOT NULL,
    address_line2 VARCHAR(255),
    city VARCHAR(100) NOT NULL,
    state VARCHAR(100) NOT NULL,
    country VARCHAR(100) NOT NULL DEFAULT 'India',
    pincode VARCHAR(15) NOT NULL,
    latitude NUMERIC(10, 7),
    longitude NUMERIC(10, 7),
    priority INT NOT NULL DEFAULT 1,
    cutoff_hour SMALLINT CHECK (cutoff_hour IS NULL OR (cutoff_hour BETWEEN 0 AND 23)),
    supports_pickup BOOLEAN NOT NULL DEFAULT true,
    supports_returns BOOLEAN NOT NULL DEFAULT true,
    is_active BOOLEAN NOT NULL DEFAULT true,
    seller_id UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at TIMESTAMPTZ,
    CONSTRAINT fk_warehouses_seller FOREIGN KEY (seller_id) REFERENCES sellers(id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX IF NOT EXISTS ux_warehouses_code
    ON warehouses (code) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX IF NOT EXISTS ux_warehouses_sr_pickup
    ON warehouses (shiprocket_pickup_location)
    WHERE shiprocket_pickup_location IS NOT NULL AND shiprocket_pickup_location <> '' AND deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_warehouses_pincode ON warehouses (pincode);
CREATE INDEX IF NOT EXISTS idx_warehouses_priority ON warehouses (priority);
CREATE INDEX IF NOT EXISTS idx_warehouses_is_active ON warehouses (is_active);
CREATE INDEX IF NOT EXISTS idx_warehouses_seller_id ON warehouses (seller_id);
CREATE INDEX IF NOT EXISTS idx_warehouses_deleted_at ON warehouses (deleted_at);

DROP TRIGGER IF EXISTS warehouses_updated_at ON warehouses;
CREATE TRIGGER warehouses_updated_at
    BEFORE UPDATE ON warehouses FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- 2. Per-warehouse inventory with optimistic locking (exact match for models.WarehouseInventory)
CREATE TABLE IF NOT EXISTS warehouse_inventories (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    warehouse_id UUID NOT NULL,
    variant_id UUID NOT NULL,
    stock_on_hand INT NOT NULL DEFAULT 0 CHECK (stock_on_hand >= 0),
    reserved_stock INT NOT NULL DEFAULT 0 CHECK (reserved_stock >= 0 AND reserved_stock <= stock_on_hand),
    damaged_stock INT NOT NULL DEFAULT 0 CHECK (damaged_stock >= 0),
    reorder_level INT NOT NULL DEFAULT 5 CHECK (reorder_level >= 0),
    bin_location VARCHAR(50),
    version BIGINT NOT NULL DEFAULT 1,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT uq_wh_variant UNIQUE (warehouse_id, variant_id),
    CONSTRAINT fk_wh_inv_warehouse FOREIGN KEY (warehouse_id) REFERENCES warehouses(id) ON DELETE RESTRICT,
    CONSTRAINT fk_wh_inv_variant FOREIGN KEY (variant_id) REFERENCES product_variants(id) ON DELETE RESTRICT
);

CREATE INDEX IF NOT EXISTS idx_wh_inv_variant_id ON warehouse_inventories (variant_id);
CREATE INDEX IF NOT EXISTS idx_wh_inv_available
    ON warehouse_inventories (variant_id, warehouse_id)
    WHERE stock_on_hand > reserved_stock;

DROP TRIGGER IF EXISTS warehouse_inventories_updated_at ON warehouse_inventories;
CREATE TRIGGER warehouse_inventories_updated_at
    BEFORE UPDATE ON warehouse_inventories FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- 3. Immutable stock audit log (exact match for models.InventoryLedger)
CREATE TABLE IF NOT EXISTS inventory_ledgers (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    warehouse_id UUID NOT NULL,
    variant_id UUID NOT NULL,
    movement_type VARCHAR(30) NOT NULL CHECK (movement_type IN (
        'inbound', 'reserve', 'release', 'dispatch', 'return', 'damage', 'adjustment'
    )),
    quantity_delta INT NOT NULL,
    balance_after INT NOT NULL,
    reference_type VARCHAR(50),
    reference_id UUID,
    note TEXT,
    created_by UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT fk_ledger_warehouse FOREIGN KEY (warehouse_id) REFERENCES warehouses(id) ON DELETE RESTRICT,
    CONSTRAINT fk_ledger_variant FOREIGN KEY (variant_id) REFERENCES product_variants(id) ON DELETE RESTRICT,
    CONSTRAINT fk_ledger_created_by FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE RESTRICT
);

CREATE INDEX IF NOT EXISTS idx_inv_ledgers_warehouse_id ON inventory_ledgers (warehouse_id);
CREATE INDEX IF NOT EXISTS idx_inv_ledgers_variant_id ON inventory_ledgers (variant_id);
CREATE INDEX IF NOT EXISTS idx_inv_ledgers_movement_type ON inventory_ledgers (movement_type);
CREATE INDEX IF NOT EXISTS idx_inv_ledgers_ref ON inventory_ledgers (reference_type, reference_id);
CREATE INDEX IF NOT EXISTS idx_inv_ledgers_wh_variant_created
    ON inventory_ledgers (warehouse_id, variant_id, created_at DESC);

-- 4. Pincode serviceability cache (reduces Shiprocket API calls & rate limits)
CREATE TABLE IF NOT EXISTS serviceable_pincodes (
    pincode VARCHAR(15) NOT NULL,
    provider VARCHAR(50) NOT NULL DEFAULT 'shiprocket',
    city VARCHAR(100),
    state VARCHAR(100),
    is_prepaid_available BOOLEAN NOT NULL DEFAULT true,
    is_cod_available BOOLEAN NOT NULL DEFAULT true,
    estimated_days_min SMALLINT,
    estimated_days_max SMALLINT,
    cached_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (pincode, provider)
);

CREATE INDEX IF NOT EXISTS idx_serviceable_pincodes_expires ON serviceable_pincodes (expires_at);

-- 5. Inter-warehouse stock transfers (future rebalancing)
CREATE TABLE IF NOT EXISTS stock_transfers (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    transfer_number VARCHAR(40) NOT NULL UNIQUE,
    source_warehouse_id UUID NOT NULL,
    dest_warehouse_id UUID NOT NULL,
    status VARCHAR(25) NOT NULL DEFAULT 'draft' CHECK (status IN (
        'draft', 'dispatched', 'in_transit', 'received', 'cancelled'
    )),
    notes TEXT,
    created_by UUID NOT NULL,
    received_by UUID,
    dispatched_at TIMESTAMPTZ,
    received_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT chk_transfer_diff_wh CHECK (source_warehouse_id <> dest_warehouse_id),
    CONSTRAINT fk_transfers_source FOREIGN KEY (source_warehouse_id) REFERENCES warehouses(id) ON DELETE RESTRICT,
    CONSTRAINT fk_transfers_dest FOREIGN KEY (dest_warehouse_id) REFERENCES warehouses(id) ON DELETE RESTRICT,
    CONSTRAINT fk_transfers_created_by FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE RESTRICT,
    CONSTRAINT fk_transfers_received_by FOREIGN KEY (received_by) REFERENCES users(id) ON DELETE RESTRICT
);

DROP TRIGGER IF EXISTS stock_transfers_updated_at ON stock_transfers;
CREATE TRIGGER stock_transfers_updated_at
    BEFORE UPDATE ON stock_transfers FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE IF NOT EXISTS stock_transfer_items (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    transfer_id UUID NOT NULL,
    variant_id UUID NOT NULL,
    quantity_sent INT NOT NULL CHECK (quantity_sent > 0),
    quantity_received INT NOT NULL DEFAULT 0 CHECK (quantity_received >= 0),
    CONSTRAINT uq_transfer_variant UNIQUE (transfer_id, variant_id),
    CONSTRAINT fk_transfer_items_transfer FOREIGN KEY (transfer_id) REFERENCES stock_transfers(id) ON DELETE CASCADE,
    CONSTRAINT fk_transfer_items_variant FOREIGN KEY (variant_id) REFERENCES product_variants(id) ON DELETE RESTRICT
);
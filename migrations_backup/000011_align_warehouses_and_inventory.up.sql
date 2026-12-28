-- 1. Warehouses: geo coordinates, priority, Shiprocket pickup location, RESTRICT user delete
ALTER TABLE warehouses ALTER COLUMN user_id DROP NOT NULL;
ALTER TABLE warehouses DROP CONSTRAINT IF EXISTS fk_warehouses_user;
ALTER TABLE warehouses
    ADD CONSTRAINT fk_warehouses_user FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE RESTRICT;

ALTER TABLE warehouses
    ALTER COLUMN name TYPE VARCHAR(150),
    ADD COLUMN IF NOT EXISTS code VARCHAR(30),
    ADD COLUMN IF NOT EXISTS shiprocket_pickup_location VARCHAR(100),
    ADD COLUMN IF NOT EXISTS contact_name VARCHAR(100) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS contact_phone VARCHAR(20) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS contact_email VARCHAR(100),
    ADD COLUMN IF NOT EXISTS address_line1 VARCHAR(255) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS address_line2 VARCHAR(255),
    ADD COLUMN IF NOT EXISTS city VARCHAR(100) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS state VARCHAR(100) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS country VARCHAR(100) NOT NULL DEFAULT 'India',
    ADD COLUMN IF NOT EXISTS pincode VARCHAR(15) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS latitude NUMERIC(10, 7),
    ADD COLUMN IF NOT EXISTS longitude NUMERIC(10, 7),
    ADD COLUMN IF NOT EXISTS priority INT NOT NULL DEFAULT 1,
    ADD COLUMN IF NOT EXISTS seller_id UUID,
    ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ;

UPDATE warehouses SET code = 'WH-' || UPPER(LEFT(id::TEXT, 8)) WHERE code IS NULL;
ALTER TABLE warehouses ALTER COLUMN code SET NOT NULL;

CREATE UNIQUE INDEX IF NOT EXISTS ux_warehouses_code
    ON warehouses (code) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX IF NOT EXISTS ux_warehouses_sr_pickup
    ON warehouses (shiprocket_pickup_location)
    WHERE shiprocket_pickup_location IS NOT NULL
      AND shiprocket_pickup_location <> ''
      AND deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_warehouses_pincode ON warehouses (pincode);
CREATE INDEX IF NOT EXISTS idx_warehouses_priority ON warehouses (priority);
CREATE INDEX IF NOT EXISTS idx_warehouses_is_active ON warehouses (is_active);
CREATE INDEX IF NOT EXISTS idx_warehouses_seller_id ON warehouses (seller_id);
CREATE INDEX IF NOT EXISTS idx_warehouses_deleted_at ON warehouses (deleted_at);

DROP TRIGGER IF EXISTS warehouses_updated_at ON warehouses;
CREATE TRIGGER warehouses_updated_at
    BEFORE UPDATE ON warehouses
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- 2. Warehouse inventories (matches models.WarehouseInventory; supersedes legacy inventory_levels)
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

CREATE INDEX IF NOT EXISTS idx_wh_inv_warehouse_id ON warehouse_inventories (warehouse_id);
CREATE INDEX IF NOT EXISTS idx_wh_inv_variant_id ON warehouse_inventories (variant_id);
CREATE INDEX IF NOT EXISTS idx_wh_inv_available
    ON warehouse_inventories (variant_id, warehouse_id)
    WHERE stock_on_hand > reserved_stock;

DROP TRIGGER IF EXISTS warehouse_inventories_updated_at ON warehouse_inventories;
CREATE TRIGGER warehouse_inventories_updated_at
    BEFORE UPDATE ON warehouse_inventories
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- 3. Inventory ledgers: immutable audit log aligned to models.InventoryLedger
ALTER TABLE inventory_ledgers
    ADD COLUMN IF NOT EXISTS movement_type VARCHAR(30) NOT NULL DEFAULT 'adjustment',
    ADD COLUMN IF NOT EXISTS quantity_delta INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS balance_after INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS reference_type VARCHAR(50),
    ADD COLUMN IF NOT EXISTS note TEXT,
    ADD COLUMN IF NOT EXISTS created_by UUID;

ALTER TABLE inventory_ledgers
    ALTER COLUMN quantity_change DROP NOT NULL,
    ALTER COLUMN reason DROP NOT NULL;

ALTER TABLE inventory_ledgers DROP CONSTRAINT IF EXISTS chk_inventory_ledgers_movement_type;
ALTER TABLE inventory_ledgers
    ADD CONSTRAINT chk_inventory_ledgers_movement_type
    CHECK (movement_type IN ('inbound', 'reserve', 'release', 'dispatch', 'return', 'damage', 'adjustment'));

ALTER TABLE inventory_ledgers DROP CONSTRAINT IF EXISTS fk_ledger_variant;
ALTER TABLE inventory_ledgers
    ADD CONSTRAINT fk_ledger_variant FOREIGN KEY (variant_id) REFERENCES product_variants(id) ON DELETE RESTRICT;

ALTER TABLE inventory_ledgers DROP CONSTRAINT IF EXISTS fk_ledger_warehouse;
ALTER TABLE inventory_ledgers
    ADD CONSTRAINT fk_ledger_warehouse FOREIGN KEY (warehouse_id) REFERENCES warehouses(id) ON DELETE RESTRICT;

ALTER TABLE inventory_ledgers DROP CONSTRAINT IF EXISTS fk_ledger_created_by;
ALTER TABLE inventory_ledgers
    ADD CONSTRAINT fk_ledger_created_by FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE RESTRICT;

CREATE INDEX IF NOT EXISTS idx_inventory_ledgers_warehouse_id ON inventory_ledgers (warehouse_id);
CREATE INDEX IF NOT EXISTS idx_inventory_ledgers_movement_type ON inventory_ledgers (movement_type);
CREATE INDEX IF NOT EXISTS idx_inventory_ledgers_reference_type ON inventory_ledgers (reference_type);
CREATE INDEX IF NOT EXISTS idx_inventory_ledgers_reference_id ON inventory_ledgers (reference_id);
CREATE INDEX IF NOT EXISTS idx_inventory_ledgers_wh_variant_created
    ON inventory_ledgers (warehouse_id, variant_id, created_at DESC);
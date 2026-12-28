DROP INDEX IF EXISTS idx_inventory_ledgers_wh_variant_created;
DROP INDEX IF EXISTS idx_inventory_ledgers_reference_id;
DROP INDEX IF EXISTS idx_inventory_ledgers_reference_type;
DROP INDEX IF EXISTS idx_inventory_ledgers_movement_type;
DROP INDEX IF EXISTS idx_inventory_ledgers_warehouse_id;
ALTER TABLE inventory_ledgers DROP CONSTRAINT IF EXISTS fk_ledger_created_by;
ALTER TABLE inventory_ledgers DROP CONSTRAINT IF EXISTS fk_ledger_warehouse;
ALTER TABLE inventory_ledgers
    ADD CONSTRAINT fk_ledger_warehouse FOREIGN KEY (warehouse_id) REFERENCES warehouses(id) ON DELETE CASCADE;
ALTER TABLE inventory_ledgers DROP CONSTRAINT IF EXISTS fk_ledger_variant;
ALTER TABLE inventory_ledgers
    ADD CONSTRAINT fk_ledger_variant FOREIGN KEY (variant_id) REFERENCES product_variants(id) ON DELETE CASCADE;
ALTER TABLE inventory_ledgers DROP CONSTRAINT IF EXISTS chk_inventory_ledgers_movement_type;
ALTER TABLE inventory_ledgers
    DROP COLUMN IF EXISTS created_by,
    DROP COLUMN IF EXISTS note,
    DROP COLUMN IF EXISTS reference_type,
    DROP COLUMN IF EXISTS balance_after,
    DROP COLUMN IF EXISTS quantity_delta,
    DROP COLUMN IF EXISTS movement_type;

DROP TRIGGER IF EXISTS warehouse_inventories_updated_at ON warehouse_inventories;
DROP TABLE IF EXISTS warehouse_inventories;

DROP TRIGGER IF EXISTS warehouses_updated_at ON warehouses;
DROP INDEX IF EXISTS idx_warehouses_deleted_at;
DROP INDEX IF EXISTS idx_warehouses_seller_id;
DROP INDEX IF EXISTS idx_warehouses_is_active;
DROP INDEX IF EXISTS idx_warehouses_priority;
DROP INDEX IF EXISTS idx_warehouses_pincode;
DROP INDEX IF EXISTS ux_warehouses_sr_pickup;
DROP INDEX IF EXISTS ux_warehouses_code;
ALTER TABLE warehouses
    DROP COLUMN IF EXISTS deleted_at,
    DROP COLUMN IF EXISTS seller_id,
    DROP COLUMN IF EXISTS priority,
    DROP COLUMN IF EXISTS longitude,
    DROP COLUMN IF EXISTS latitude,
    DROP COLUMN IF EXISTS pincode,
    DROP COLUMN IF EXISTS country,
    DROP COLUMN IF EXISTS state,
    DROP COLUMN IF EXISTS city,
    DROP COLUMN IF EXISTS address_line2,
    DROP COLUMN IF EXISTS address_line1,
    DROP COLUMN IF EXISTS contact_email,
    DROP COLUMN IF EXISTS contact_phone,
    DROP COLUMN IF EXISTS contact_name,
    DROP COLUMN IF EXISTS shiprocket_pickup_location,
    DROP COLUMN IF EXISTS code;
ALTER TABLE warehouses DROP CONSTRAINT IF EXISTS fk_warehouses_user;
ALTER TABLE warehouses
    ADD CONSTRAINT fk_warehouses_user FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;
-- Down migration: rollback orders, payments, shipments, invoices, notifications, coupons

-- 1. Drop indexes
DROP INDEX IF EXISTS idx_notifications_user_id;
DROP INDEX IF EXISTS idx_shipments_address_id;
DROP INDEX IF EXISTS idx_shipments_order_id;
DROP INDEX IF EXISTS idx_payments_user_id;
DROP INDEX IF EXISTS idx_payments_order_id;
DROP INDEX IF EXISTS idx_order_items_order_id;
DROP INDEX IF EXISTS idx_orders_user_id;

-- 2. Drop tables (child -> parent order)
DROP TABLE IF EXISTS coupon_usages;
DROP TABLE IF EXISTS coupons;
DROP TABLE IF EXISTS notifications;
DROP TABLE IF EXISTS invoices;
DROP TABLE IF EXISTS shipments;
DROP TABLE IF EXISTS payments;
DROP TABLE IF EXISTS order_items;
DROP TABLE IF EXISTS orders;

-- 3. Drop ENUM types (last, after dependent tables are dropped)
DROP TYPE IF EXISTS shipment_status;
DROP TYPE IF EXISTS payment_status;
DROP TYPE IF EXISTS order_status;
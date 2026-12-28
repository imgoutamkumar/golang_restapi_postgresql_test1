-- 1. Orders: BIGINT paise, VARCHAR statuses, Razorpay + JSONB addresses, RESTRICT user delete
ALTER TABLE orders ALTER COLUMN status DROP DEFAULT;
ALTER TABLE orders ALTER COLUMN status TYPE VARCHAR(20) USING status::TEXT;
ALTER TABLE orders ALTER COLUMN status SET DEFAULT 'pending';

ALTER TABLE orders ALTER COLUMN payment_status DROP DEFAULT;
ALTER TABLE orders ALTER COLUMN payment_status TYPE VARCHAR(20) USING payment_status::TEXT;
UPDATE orders SET payment_status = 'pending' WHERE payment_status IS NULL;
ALTER TABLE orders ALTER COLUMN payment_status SET DEFAULT 'pending';
ALTER TABLE orders ALTER COLUMN payment_status SET NOT NULL;

UPDATE orders SET payment_method = 'prepaid' WHERE payment_method IS NULL;
ALTER TABLE orders
    ALTER COLUMN payment_method TYPE VARCHAR(20),
    ALTER COLUMN payment_method SET DEFAULT 'prepaid',
    ALTER COLUMN payment_method SET NOT NULL;

ALTER TABLE orders ALTER COLUMN discount_amount DROP DEFAULT;
ALTER TABLE orders ALTER COLUMN tax_amount DROP DEFAULT;
ALTER TABLE orders ALTER COLUMN shipping_amount DROP DEFAULT;

ALTER TABLE orders
    ALTER COLUMN subtotal TYPE BIGINT USING ROUND(subtotal * 100)::BIGINT,
    ALTER COLUMN discount_amount TYPE BIGINT USING ROUND(COALESCE(discount_amount, 0) * 100)::BIGINT,
    ALTER COLUMN tax_amount TYPE BIGINT USING ROUND(COALESCE(tax_amount, 0) * 100)::BIGINT,
    ALTER COLUMN shipping_amount TYPE BIGINT USING ROUND(COALESCE(shipping_amount, 0) * 100)::BIGINT,
    ALTER COLUMN total_amount TYPE BIGINT USING ROUND(total_amount * 100)::BIGINT;

ALTER TABLE orders
    ALTER COLUMN discount_amount SET DEFAULT 0,
    ALTER COLUMN tax_amount SET DEFAULT 0,
    ALTER COLUMN shipping_amount SET DEFAULT 0,
    ADD COLUMN IF NOT EXISTS razorpay_order_id VARCHAR(100),
    ADD COLUMN IF NOT EXISTS coupon_code VARCHAR(50),
    ADD COLUMN IF NOT EXISTS shipping_address JSONB,
    ADD COLUMN IF NOT EXISTS billing_address JSONB;

ALTER TABLE orders DROP CONSTRAINT IF EXISTS fk_orders_user;
ALTER TABLE orders
    ADD CONSTRAINT fk_orders_user FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE RESTRICT;

CREATE INDEX IF NOT EXISTS idx_orders_razorpay_order_id ON orders (razorpay_order_id);
CREATE INDEX IF NOT EXISTS idx_orders_status ON orders (status);
CREATE INDEX IF NOT EXISTS idx_orders_payment_status ON orders (payment_status);
CREATE INDEX IF NOT EXISTS idx_orders_deleted_at ON orders (deleted_at);

-- 2. Order items: SKU snapshot, BIGINT paise, GST HSN, fulfillment status, RESTRICT variant delete
ALTER TABLE order_items
    ADD COLUMN IF NOT EXISTS sku VARCHAR(100) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS product_price BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS tax_amount BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS hsn_code VARCHAR(20),
    ADD COLUMN IF NOT EXISTS fulfillment_status VARCHAR(20) NOT NULL DEFAULT 'unfulfilled';

UPDATE order_items
SET product_price = ROUND(product_variant_price * 100)::BIGINT
WHERE product_price = 0 AND product_variant_price IS NOT NULL;

ALTER TABLE order_items
    ALTER COLUMN product_variant_name DROP NOT NULL,
    ALTER COLUMN product_variant_price DROP NOT NULL;

ALTER TABLE order_items ALTER COLUMN discount_percent DROP DEFAULT;
ALTER TABLE order_items
    ALTER COLUMN discount_percent TYPE NUMERIC(5, 2)
    USING COALESCE(discount_percent, 0)::NUMERIC(5, 2);
ALTER TABLE order_items ALTER COLUMN discount_percent SET DEFAULT 0;

ALTER TABLE order_items
    ALTER COLUMN total_price TYPE BIGINT USING ROUND(total_price * 100)::BIGINT;

ALTER TABLE order_items DROP CONSTRAINT IF EXISTS fk_order_items_variant;
ALTER TABLE order_items
    ADD CONSTRAINT fk_order_items_variant FOREIGN KEY (variant_id) REFERENCES product_variants(id) ON DELETE RESTRICT;

CREATE INDEX IF NOT EXISTS idx_order_items_variant_id ON order_items (variant_id);

-- 3. Payments: Razorpay columns, BIGINT paise, partial unique payment ID, RESTRICT deletes
ALTER TABLE payments
    ADD COLUMN IF NOT EXISTS razorpay_order_id VARCHAR(100) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS razorpay_payment_id VARCHAR(100) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS payment_method VARCHAR(20) NOT NULL DEFAULT 'prepaid',
    ADD COLUMN IF NOT EXISTS gateway_payload JSONB;

UPDATE payments
SET razorpay_payment_id = provider_payment_id
WHERE razorpay_payment_id = '' AND provider_payment_id IS NOT NULL;

ALTER TABLE payments
    ALTER COLUMN provider_payment_id DROP NOT NULL,
    ALTER COLUMN amount TYPE BIGINT USING ROUND(amount * 100)::BIGINT;

ALTER TABLE payments ALTER COLUMN status DROP DEFAULT;
ALTER TABLE payments ALTER COLUMN status TYPE VARCHAR(20) USING status::TEXT;
UPDATE payments SET status = 'pending' WHERE status IS NULL;
ALTER TABLE payments ALTER COLUMN status SET DEFAULT 'pending';
ALTER TABLE payments ALTER COLUMN status SET NOT NULL;

ALTER TABLE payments DROP CONSTRAINT IF EXISTS fk_payment_order;
ALTER TABLE payments
    ADD CONSTRAINT fk_payment_order FOREIGN KEY (order_id) REFERENCES orders(id) ON DELETE RESTRICT;

ALTER TABLE payments DROP CONSTRAINT IF EXISTS fk_payment_user;
ALTER TABLE payments
    ADD CONSTRAINT fk_payment_user FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE RESTRICT;

CREATE INDEX IF NOT EXISTS idx_payments_razorpay_order_id ON payments (razorpay_order_id);
CREATE UNIQUE INDEX IF NOT EXISTS ux_payments_razorpay_payment_id
    ON payments (razorpay_payment_id)
    WHERE razorpay_payment_id <> '';

-- 4. Invoices: Indian GST breakdown in BIGINT paise
UPDATE invoices SET invoice_number = 'INV-' || id::TEXT WHERE invoice_number IS NULL;
ALTER TABLE invoices
    ALTER COLUMN invoice_number SET NOT NULL,
    ADD COLUMN IF NOT EXISTS seller_gstin VARCHAR(20),
    ADD COLUMN IF NOT EXISTS customer_gstin VARCHAR(20),
    ADD COLUMN IF NOT EXISTS taxable_amount BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS cgst_amount BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS sgst_amount BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS igst_amount BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS pdf_url TEXT,
    ALTER COLUMN total_amount TYPE BIGINT USING ROUND(COALESCE(total_amount, 0) * 100)::BIGINT;
ALTER TABLE invoices
    ALTER COLUMN total_amount SET DEFAULT 0,
    ALTER COLUMN total_amount SET NOT NULL;

ALTER TABLE invoices DROP CONSTRAINT IF EXISTS fk_invoice_order;
ALTER TABLE invoices
    ADD CONSTRAINT fk_invoice_order FOREIGN KEY (order_id) REFERENCES orders(id) ON DELETE RESTRICT;
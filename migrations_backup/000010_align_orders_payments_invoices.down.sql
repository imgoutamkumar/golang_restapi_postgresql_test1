ALTER TABLE invoices
    DROP COLUMN IF EXISTS pdf_url,
    DROP COLUMN IF EXISTS igst_amount,
    DROP COLUMN IF EXISTS sgst_amount,
    DROP COLUMN IF EXISTS cgst_amount,
    DROP COLUMN IF EXISTS taxable_amount,
    DROP COLUMN IF EXISTS customer_gstin,
    DROP COLUMN IF EXISTS seller_gstin;
ALTER TABLE invoices ALTER COLUMN total_amount DROP DEFAULT;
ALTER TABLE invoices
    ALTER COLUMN total_amount TYPE NUMERIC(10, 2)
    USING ROUND(total_amount::NUMERIC / 100.0, 2)::NUMERIC(10, 2);
ALTER TABLE invoices ALTER COLUMN invoice_number DROP NOT NULL;

DROP INDEX IF EXISTS ux_payments_razorpay_payment_id;
DROP INDEX IF EXISTS idx_payments_razorpay_order_id;
ALTER TABLE payments DROP CONSTRAINT IF EXISTS fk_payment_user;
ALTER TABLE payments
    ADD CONSTRAINT fk_payment_user FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;
ALTER TABLE payments DROP CONSTRAINT IF EXISTS fk_payment_order;
ALTER TABLE payments
    ADD CONSTRAINT fk_payment_order FOREIGN KEY (order_id) REFERENCES orders(id) ON DELETE CASCADE;
ALTER TABLE payments ALTER COLUMN status DROP DEFAULT;
ALTER TABLE payments
    ALTER COLUMN status TYPE payment_status
    USING status::payment_status;
ALTER TABLE payments ALTER COLUMN status SET DEFAULT 'pending'::payment_status;
ALTER TABLE payments
    ALTER COLUMN amount TYPE NUMERIC(10, 2)
    USING ROUND(amount::NUMERIC / 100.0, 2)::NUMERIC(10, 2);
ALTER TABLE payments
    DROP COLUMN IF EXISTS gateway_payload,
    DROP COLUMN IF EXISTS payment_method,
    DROP COLUMN IF EXISTS razorpay_payment_id,
    DROP COLUMN IF EXISTS razorpay_order_id;

DROP INDEX IF EXISTS idx_order_items_variant_id;
ALTER TABLE order_items DROP CONSTRAINT IF EXISTS fk_order_items_variant;
ALTER TABLE order_items
    ADD CONSTRAINT fk_order_items_variant FOREIGN KEY (variant_id) REFERENCES product_variants(id) ON DELETE CASCADE;
ALTER TABLE order_items
    ALTER COLUMN total_price TYPE NUMERIC(10, 2)
    USING ROUND(total_price::NUMERIC / 100.0, 2)::NUMERIC(10, 2);
ALTER TABLE order_items ALTER COLUMN discount_percent DROP DEFAULT;
ALTER TABLE order_items
    ALTER COLUMN discount_percent TYPE NUMERIC(10, 2)
    USING discount_percent::NUMERIC(10, 2);
ALTER TABLE order_items
    DROP COLUMN IF EXISTS fulfillment_status,
    DROP COLUMN IF EXISTS hsn_code,
    DROP COLUMN IF EXISTS tax_amount,
    DROP COLUMN IF EXISTS product_price,
    DROP COLUMN IF EXISTS sku;

DROP INDEX IF EXISTS idx_orders_deleted_at;
DROP INDEX IF EXISTS idx_orders_payment_status;
DROP INDEX IF EXISTS idx_orders_status;
DROP INDEX IF EXISTS idx_orders_razorpay_order_id;
ALTER TABLE orders DROP CONSTRAINT IF EXISTS fk_orders_user;
ALTER TABLE orders
    ADD CONSTRAINT fk_orders_user FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;
ALTER TABLE orders
    DROP COLUMN IF EXISTS billing_address,
    DROP COLUMN IF EXISTS shipping_address,
    DROP COLUMN IF EXISTS coupon_code,
    DROP COLUMN IF EXISTS razorpay_order_id;
ALTER TABLE orders ALTER COLUMN discount_amount DROP DEFAULT;
ALTER TABLE orders ALTER COLUMN tax_amount DROP DEFAULT;
ALTER TABLE orders ALTER COLUMN shipping_amount DROP DEFAULT;
ALTER TABLE orders
    ALTER COLUMN subtotal TYPE NUMERIC(10, 2) USING ROUND(subtotal::NUMERIC / 100.0, 2)::NUMERIC(10, 2),
    ALTER COLUMN discount_amount TYPE NUMERIC(10, 2) USING ROUND(discount_amount::NUMERIC / 100.0, 2)::NUMERIC(10, 2),
    ALTER COLUMN tax_amount TYPE NUMERIC(10, 2) USING ROUND(tax_amount::NUMERIC / 100.0, 2)::NUMERIC(10, 2),
    ALTER COLUMN shipping_amount TYPE NUMERIC(10, 2) USING ROUND(shipping_amount::NUMERIC / 100.0, 2)::NUMERIC(10, 2),
    ALTER COLUMN total_amount TYPE NUMERIC(10, 2) USING ROUND(total_amount::NUMERIC / 100.0, 2)::NUMERIC(10, 2);
ALTER TABLE orders
    ALTER COLUMN discount_amount SET DEFAULT 0,
    ALTER COLUMN tax_amount SET DEFAULT 0,
    ALTER COLUMN shipping_amount SET DEFAULT 0;
ALTER TABLE orders ALTER COLUMN payment_status DROP DEFAULT;
ALTER TABLE orders
    ALTER COLUMN payment_status TYPE payment_status
    USING payment_status::payment_status;
ALTER TABLE orders ALTER COLUMN payment_status SET DEFAULT 'pending'::payment_status;
ALTER TABLE orders ALTER COLUMN status DROP DEFAULT;
ALTER TABLE orders
    ALTER COLUMN status TYPE order_status
    USING status::order_status;
ALTER TABLE orders ALTER COLUMN status SET DEFAULT 'pending'::order_status;
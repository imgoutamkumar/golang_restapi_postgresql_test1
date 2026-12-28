-- 1. Sellers (created first so warehouses.seller_id FK can attach cleanly)
-- When enabling AES-256-GCM encryption for pan/gstin, add blind-index hash columns in 000014+
CREATE TABLE IF NOT EXISTS sellers (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL,
    store_name VARCHAR(150) NOT NULL,
    slug VARCHAR(160) NOT NULL,
    gstin VARCHAR(20),
    pan VARCHAR(20),
    commission_rate NUMERIC(5, 2) NOT NULL DEFAULT 10.00
        CHECK (commission_rate >= 0 AND commission_rate <= 100),
    is_verified BOOLEAN NOT NULL DEFAULT false,
    is_active BOOLEAN NOT NULL DEFAULT true,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at TIMESTAMPTZ,
    CONSTRAINT fk_sellers_user FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX IF NOT EXISTS ux_sellers_user_id
    ON sellers (user_id) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX IF NOT EXISTS ux_sellers_store_name
    ON sellers (store_name) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX IF NOT EXISTS ux_sellers_slug
    ON sellers (slug) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX IF NOT EXISTS ux_sellers_gstin
    ON sellers (gstin)
    WHERE gstin IS NOT NULL AND gstin <> '' AND deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_sellers_is_verified ON sellers (is_verified);
CREATE INDEX IF NOT EXISTS idx_sellers_is_active ON sellers (is_active);
CREATE INDEX IF NOT EXISTS idx_sellers_deleted_at ON sellers (deleted_at);

DROP TRIGGER IF EXISTS sellers_updated_at ON sellers;
CREATE TRIGGER sellers_updated_at
    BEFORE UPDATE ON sellers
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE warehouses DROP CONSTRAINT IF EXISTS fk_warehouses_seller;
ALTER TABLE warehouses
    ADD CONSTRAINT fk_warehouses_seller FOREIGN KEY (seller_id) REFERENCES sellers(id) ON DELETE RESTRICT;

-- 2. Return requests
CREATE TABLE IF NOT EXISTS return_requests (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id UUID NOT NULL,
    order_item_id UUID NOT NULL,
    user_id UUID NOT NULL,
    return_warehouse_id UUID,
    reverse_shipment_id UUID,
    type VARCHAR(20) NOT NULL CHECK (type IN ('refund', 'exchange')),
    quantity INT NOT NULL CHECK (quantity > 0),
    reason VARCHAR(100) NOT NULL,
    comments TEXT,
    proof_images JSONB NOT NULL DEFAULT '[]'::jsonb,
    status VARCHAR(30) NOT NULL DEFAULT 'requested'
        CHECK (status IN (
            'requested', 'approved', 'rejected', 'pickup_assigned',
            'in_transit', 'received_at_hub', 'qc_passed', 'qc_failed', 'completed'
        )),
    qc_notes TEXT,
    exchange_variant_id UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT fk_returns_order FOREIGN KEY (order_id) REFERENCES orders(id) ON DELETE RESTRICT,
    CONSTRAINT fk_returns_order_item FOREIGN KEY (order_item_id) REFERENCES order_items(id) ON DELETE RESTRICT,
    CONSTRAINT fk_returns_user FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE RESTRICT,
    CONSTRAINT fk_returns_warehouse FOREIGN KEY (return_warehouse_id) REFERENCES warehouses(id) ON DELETE RESTRICT,
    CONSTRAINT fk_returns_reverse_shipment FOREIGN KEY (reverse_shipment_id) REFERENCES shipments(id) ON DELETE SET NULL,
    CONSTRAINT fk_returns_exchange_variant FOREIGN KEY (exchange_variant_id) REFERENCES product_variants(id) ON DELETE RESTRICT
);

CREATE INDEX IF NOT EXISTS idx_return_requests_order_id ON return_requests (order_id);
CREATE INDEX IF NOT EXISTS idx_return_requests_order_item_id ON return_requests (order_item_id);
CREATE INDEX IF NOT EXISTS idx_return_requests_user_id ON return_requests (user_id);
CREATE INDEX IF NOT EXISTS idx_return_requests_warehouse_id ON return_requests (return_warehouse_id);
CREATE INDEX IF NOT EXISTS idx_return_requests_reverse_shipment_id ON return_requests (reverse_shipment_id);
CREATE INDEX IF NOT EXISTS idx_return_requests_status ON return_requests (status);

DROP TRIGGER IF EXISTS return_requests_updated_at ON return_requests;
CREATE TRIGGER return_requests_updated_at
    BEFORE UPDATE ON return_requests
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- 3. Refunds (partial unique index avoids empty-string collisions for COD refunds)
CREATE TABLE IF NOT EXISTS refunds (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id UUID NOT NULL,
    payment_id UUID,
    return_request_id UUID,
    razorpay_refund_id VARCHAR(100),
    amount BIGINT NOT NULL CHECK (amount > 0),
    method VARCHAR(30) NOT NULL
        CHECK (method IN ('original_source', 'store_credit', 'upi', 'bank_transfer')),
    status VARCHAR(20) NOT NULL DEFAULT 'initiated'
        CHECK (status IN ('initiated', 'processed', 'failed')),
    failure_reason TEXT,
    processed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT fk_refunds_order FOREIGN KEY (order_id) REFERENCES orders(id) ON DELETE RESTRICT,
    CONSTRAINT fk_refunds_payment FOREIGN KEY (payment_id) REFERENCES payments(id) ON DELETE RESTRICT,
    CONSTRAINT fk_refunds_return_request FOREIGN KEY (return_request_id) REFERENCES return_requests(id) ON DELETE SET NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS ux_refunds_razorpay_refund_id
    ON refunds (razorpay_refund_id)
    WHERE razorpay_refund_id IS NOT NULL AND razorpay_refund_id <> '';
CREATE INDEX IF NOT EXISTS idx_refunds_order_id ON refunds (order_id);
CREATE INDEX IF NOT EXISTS idx_refunds_payment_id ON refunds (payment_id);
CREATE INDEX IF NOT EXISTS idx_refunds_return_request_id ON refunds (return_request_id);
CREATE INDEX IF NOT EXISTS idx_refunds_status ON refunds (status);

DROP TRIGGER IF EXISTS refunds_updated_at ON refunds;
CREATE TRIGGER refunds_updated_at
    BEFORE UPDATE ON refunds
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- 4. Product reviews (matches models.ProductReview)
CREATE TABLE IF NOT EXISTS product_reviews (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    product_id UUID NOT NULL,
    user_id UUID NOT NULL,
    order_item_id UUID,
    rating INT NOT NULL CHECK (rating >= 1 AND rating <= 5),
    title VARCHAR(150),
    comment TEXT,
    images JSONB NOT NULL DEFAULT '[]'::jsonb,
    is_verified_purchase BOOLEAN NOT NULL DEFAULT false,
    is_approved BOOLEAN NOT NULL DEFAULT true,
    helpful_count INT NOT NULL DEFAULT 0 CHECK (helpful_count >= 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at TIMESTAMPTZ,
    CONSTRAINT fk_product_reviews_product FOREIGN KEY (product_id) REFERENCES products(id) ON DELETE CASCADE,
    CONSTRAINT fk_product_reviews_user FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
    CONSTRAINT fk_product_reviews_order_item FOREIGN KEY (order_item_id) REFERENCES order_items(id) ON DELETE SET NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS ux_product_reviews_user_product
    ON product_reviews (product_id, user_id) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_product_reviews_order_item_id ON product_reviews (order_item_id);
CREATE INDEX IF NOT EXISTS idx_product_reviews_rating ON product_reviews (rating);
CREATE INDEX IF NOT EXISTS idx_product_reviews_is_approved ON product_reviews (is_approved);
CREATE INDEX IF NOT EXISTS idx_product_reviews_created_at ON product_reviews (created_at DESC);
CREATE INDEX IF NOT EXISTS idx_product_reviews_deleted_at ON product_reviews (deleted_at);

DROP TRIGGER IF EXISTS product_reviews_updated_at ON product_reviews;
CREATE TRIGGER product_reviews_updated_at
    BEFORE UPDATE ON product_reviews
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- 5. Webhook events (Razorpay / Shiprocket idempotency log)
CREATE TABLE IF NOT EXISTS webhook_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    provider VARCHAR(50) NOT NULL,
    event_id VARCHAR(150) NOT NULL,
    event_type VARCHAR(100) NOT NULL,
    payload JSONB NOT NULL,
    status VARCHAR(20) NOT NULL DEFAULT 'received'
        CHECK (status IN ('received', 'processed', 'failed')),
    error_message TEXT,
    processed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT uq_webhook_provider_event UNIQUE (provider, event_id)
);

CREATE INDEX IF NOT EXISTS idx_webhook_events_event_type ON webhook_events (event_type);
CREATE INDEX IF NOT EXISTS idx_webhook_events_status ON webhook_events (status);
CREATE INDEX IF NOT EXISTS idx_webhook_events_created_at ON webhook_events (created_at DESC);
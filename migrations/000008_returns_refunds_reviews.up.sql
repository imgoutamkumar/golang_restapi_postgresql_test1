-- 1. Return & Exchange Requests (exact match for models.ReturnRequest + optional QC/pickup fields)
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
    status VARCHAR(30) NOT NULL DEFAULT 'requested' CHECK (status IN (
        'requested', 'approved', 'rejected', 'pickup_assigned',
        'in_transit', 'received_at_hub', 'qc_passed', 'qc_failed', 'completed'
    )),
    qc_notes TEXT,
    qc_checked_by UUID,
    pickup_otp_hash VARCHAR(255),
    pickup_scheduled_at TIMESTAMPTZ,
    received_at TIMESTAMPTZ,
    qc_passed_at TIMESTAMPTZ,
    exchange_variant_id UUID,
    exchange_order_id UUID,
    exchange_shipment_id UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT fk_returns_order FOREIGN KEY (order_id) REFERENCES orders(id) ON DELETE RESTRICT,
    CONSTRAINT fk_returns_order_item FOREIGN KEY (order_item_id) REFERENCES order_items(id) ON DELETE RESTRICT,
    CONSTRAINT fk_returns_user FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE RESTRICT,
    CONSTRAINT fk_returns_warehouse FOREIGN KEY (return_warehouse_id) REFERENCES warehouses(id) ON DELETE RESTRICT,
    CONSTRAINT fk_returns_reverse_shipment FOREIGN KEY (reverse_shipment_id) REFERENCES shipments(id) ON DELETE SET NULL,
    CONSTRAINT fk_returns_qc_by FOREIGN KEY (qc_checked_by) REFERENCES users(id) ON DELETE RESTRICT,
    CONSTRAINT fk_returns_exchange_variant FOREIGN KEY (exchange_variant_id) REFERENCES product_variants(id) ON DELETE RESTRICT,
    CONSTRAINT fk_returns_exchange_order FOREIGN KEY (exchange_order_id) REFERENCES orders(id) ON DELETE RESTRICT,
    CONSTRAINT fk_returns_exchange_shipment FOREIGN KEY (exchange_shipment_id) REFERENCES shipments(id) ON DELETE SET NULL
);

CREATE INDEX IF NOT EXISTS idx_returns_order_id ON return_requests (order_id);
CREATE INDEX IF NOT EXISTS idx_returns_order_item_id ON return_requests (order_item_id);
CREATE INDEX IF NOT EXISTS idx_returns_user_id ON return_requests (user_id);
CREATE INDEX IF NOT EXISTS idx_returns_warehouse_id ON return_requests (return_warehouse_id);
CREATE INDEX IF NOT EXISTS idx_returns_reverse_shipment_id ON return_requests (reverse_shipment_id);
CREATE INDEX IF NOT EXISTS idx_returns_status ON return_requests (status);

DROP TRIGGER IF EXISTS return_requests_updated_at ON return_requests;
CREATE TRIGGER return_requests_updated_at
    BEFORE UPDATE ON return_requests FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- 2. Refunds (exact match for models.Refund + maker-checker, idempotency & encrypted COD payout ref)
CREATE TABLE IF NOT EXISTS refunds (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id UUID NOT NULL,
    payment_id UUID,                               -- Nullable for COD UPI/bank refunds
    return_request_id UUID,
    razorpay_refund_id VARCHAR(100),
    idempotency_key VARCHAR(120),
    amount BIGINT NOT NULL CHECK (amount > 0),     -- Paise
    method VARCHAR(30) NOT NULL CHECK (method IN (
        'original_source', 'store_credit', 'upi', 'bank_transfer'
    )),
    beneficiary_ref_encrypted TEXT,                -- AES-256-GCM ciphertext for COD UPI/account
    status VARCHAR(20) NOT NULL DEFAULT 'initiated'
        CHECK (status IN ('initiated', 'processed', 'failed')),
    requested_by UUID,
    approved_by UUID,
    failure_reason TEXT,
    processed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT fk_refunds_order FOREIGN KEY (order_id) REFERENCES orders(id) ON DELETE RESTRICT,
    CONSTRAINT fk_refunds_payment FOREIGN KEY (payment_id) REFERENCES payments(id) ON DELETE RESTRICT,
    CONSTRAINT fk_refunds_return_request FOREIGN KEY (return_request_id) REFERENCES return_requests(id) ON DELETE SET NULL,
    CONSTRAINT fk_refunds_requested_by FOREIGN KEY (requested_by) REFERENCES users(id) ON DELETE RESTRICT,
    CONSTRAINT fk_refunds_approved_by FOREIGN KEY (approved_by) REFERENCES users(id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX IF NOT EXISTS ux_refunds_razorpay_refund_id
    ON refunds (razorpay_refund_id)
    WHERE razorpay_refund_id IS NOT NULL AND razorpay_refund_id <> '';
CREATE UNIQUE INDEX IF NOT EXISTS ux_refunds_idempotency_key
    ON refunds (idempotency_key)
    WHERE idempotency_key IS NOT NULL AND idempotency_key <> '';
CREATE INDEX IF NOT EXISTS idx_refunds_order_id ON refunds (order_id);
CREATE INDEX IF NOT EXISTS idx_refunds_payment_id ON refunds (payment_id);
CREATE INDEX IF NOT EXISTS idx_refunds_return_request_id ON refunds (return_request_id);
CREATE INDEX IF NOT EXISTS idx_refunds_status ON refunds (status);

DROP TRIGGER IF EXISTS refunds_updated_at ON refunds;
CREATE TRIGGER refunds_updated_at
    BEFORE UPDATE ON refunds FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- 3. Refund items (partial / item-level refund tracking)
CREATE TABLE IF NOT EXISTS refund_items (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    refund_id UUID NOT NULL,
    order_item_id UUID NOT NULL,
    quantity INT NOT NULL CHECK (quantity > 0),
    amount BIGINT NOT NULL CHECK (amount > 0),
    tax_amount BIGINT NOT NULL DEFAULT 0 CHECK (tax_amount >= 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT uq_refund_order_item UNIQUE (refund_id, order_item_id),
    CONSTRAINT fk_refund_items_refund FOREIGN KEY (refund_id) REFERENCES refunds(id) ON DELETE CASCADE,
    CONSTRAINT fk_refund_items_order_item FOREIGN KEY (order_item_id) REFERENCES order_items(id) ON DELETE RESTRICT
);

-- 4. Product reviews (exact match for models.ProductReview)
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
    BEFORE UPDATE ON product_reviews FOR EACH ROW EXECUTE FUNCTION set_updated_at();
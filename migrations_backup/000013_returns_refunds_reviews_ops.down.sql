DROP TABLE IF EXISTS webhook_events;

DROP TRIGGER IF EXISTS product_reviews_updated_at ON product_reviews;
DROP TABLE IF EXISTS product_reviews;

DROP TRIGGER IF EXISTS refunds_updated_at ON refunds;
DROP TABLE IF EXISTS refunds;

DROP TRIGGER IF EXISTS return_requests_updated_at ON return_requests;
DROP TABLE IF EXISTS return_requests;

ALTER TABLE warehouses DROP CONSTRAINT IF EXISTS fk_warehouses_seller;

DROP TRIGGER IF EXISTS sellers_updated_at ON sellers;
DROP TABLE IF EXISTS sellers;
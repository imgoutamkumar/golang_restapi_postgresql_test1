DROP INDEX IF EXISTS idx_wishlist_items_created_at;
ALTER TABLE wishlist_items DROP COLUMN IF EXISTS created_at;
ALTER TABLE wishlists ALTER COLUMN name DROP NOT NULL;

DROP TRIGGER IF EXISTS cart_items_updated_at ON cart_items;
ALTER TABLE cart_items
    DROP COLUMN IF EXISTS updated_at,
    DROP COLUMN IF EXISTS created_at;
ALTER TABLE carts ADD CONSTRAINT carts_user_id_key UNIQUE (user_id);

DROP INDEX IF EXISTS idx_product_images_deleted_at;
DROP INDEX IF EXISTS idx_product_images_variant_id;
DROP INDEX IF EXISTS ux_product_primary_image;
CREATE UNIQUE INDEX IF NOT EXISTS ux_product_primary_image
    ON product_images (variant_id) WHERE is_primary = true;

DROP TRIGGER IF EXISTS product_variants_updated_at ON product_variants;
DROP INDEX IF EXISTS idx_product_variants_deleted_at;
DROP INDEX IF EXISTS idx_product_variants_status;
DROP INDEX IF EXISTS ux_default_variant_per_product;
CREATE UNIQUE INDEX IF NOT EXISTS ux_default_variant_per_product
    ON product_variants (product_id) WHERE is_default = true;
DROP INDEX IF EXISTS ux_product_variants_slug_active;
ALTER TABLE product_variants
    DROP COLUMN IF EXISTS deleted_at,
    DROP COLUMN IF EXISTS tax_rate_percent,
    DROP COLUMN IF EXISTS hsn_code,
    DROP COLUMN IF EXISTS height_cm,
    DROP COLUMN IF EXISTS breadth_cm,
    DROP COLUMN IF EXISTS length_cm,
    DROP COLUMN IF EXISTS weight_grams;
ALTER TABLE product_variants ADD CONSTRAINT product_variants_slug_key UNIQUE (slug);
ALTER TABLE product_variants ALTER COLUMN discount_percent DROP DEFAULT;
ALTER TABLE product_variants
    ALTER COLUMN discount_percent TYPE NUMERIC(10, 2)
    USING discount_percent::NUMERIC(10, 2);
ALTER TABLE product_variants
    ALTER COLUMN price TYPE NUMERIC(10, 2)
    USING ROUND(price::NUMERIC / 100.0, 2)::NUMERIC(10, 2);

DROP INDEX IF EXISTS idx_products_deleted_at;
DROP INDEX IF EXISTS idx_products_name;
ALTER TABLE products DROP CONSTRAINT IF EXISTS fk_products_users;
ALTER TABLE products
    ADD CONSTRAINT fk_products_users FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE CASCADE;
ALTER TABLE products ADD CONSTRAINT products_slug_key UNIQUE (slug);
ALTER TABLE products ALTER COLUMN status DROP DEFAULT;
ALTER TABLE products
    ALTER COLUMN status TYPE product_status
    USING status::product_status;
ALTER TABLE products ALTER COLUMN status SET DEFAULT 'draft'::product_status;
ALTER TABLE products
    ALTER COLUMN base_price TYPE NUMERIC(10, 2)
    USING ROUND(base_price::NUMERIC / 100.0, 2)::NUMERIC(10, 2);

ALTER TABLE attribute_values DROP COLUMN IF EXISTS created_at;
ALTER TABLE attribute_types DROP COLUMN IF EXISTS created_at;
DROP TRIGGER IF EXISTS categories_updated_at ON categories;
ALTER TABLE categories DROP COLUMN IF EXISTS updated_at;
DROP TRIGGER IF EXISTS brands_updated_at ON brands;
DROP INDEX IF EXISTS idx_brands_deleted_at;
ALTER TABLE brands
    DROP COLUMN IF EXISTS deleted_at,
    DROP COLUMN IF EXISTS updated_at,
    DROP COLUMN IF EXISTS created_at;

DROP INDEX IF EXISTS idx_banner_images_deleted_at;
DROP INDEX IF EXISTS idx_banner_images_sort_order;
DROP INDEX IF EXISTS idx_banners_deleted_at;
DROP INDEX IF EXISTS idx_banners_end_date;
DROP INDEX IF EXISTS idx_banners_start_date;
DROP INDEX IF EXISTS idx_banners_type;
ALTER TABLE banner_images DROP CONSTRAINT IF EXISTS fk_banner_user;
ALTER TABLE banner_images
    ADD CONSTRAINT fk_banner_user FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE CASCADE;
ALTER TABLE banners DROP CONSTRAINT IF EXISTS fk_banners_users;
ALTER TABLE banners
    ADD CONSTRAINT fk_banners_users FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE CASCADE;
ALTER TABLE banners DROP COLUMN IF EXISTS name;

DROP TRIGGER IF EXISTS addresses_updated_at ON addresses;
DROP TABLE IF EXISTS addresses;

DROP INDEX IF EXISTS idx_password_resets_expires_at;
DO $$
BEGIN
    IF to_regclass('public.password_resets') IS NOT NULL
       AND to_regclass('public.password_reset') IS NULL THEN
        ALTER TABLE password_resets RENAME TO password_reset;
    END IF;
END $$;

DROP INDEX IF EXISTS ux_users_phone;
DROP INDEX IF EXISTS ux_users_email;
CREATE UNIQUE INDEX IF NOT EXISTS ux_users_email
    ON users (email) WHERE deleted_at IS NULL;
ALTER TABLE users DROP COLUMN IF EXISTS phone;
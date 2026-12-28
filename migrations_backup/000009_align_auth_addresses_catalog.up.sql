-- 1. Users: align phone + gender width + case-insensitive email uniqueness
ALTER TABLE users DROP CONSTRAINT IF EXISTS users_gender_check;
ALTER TABLE users
    ALTER COLUMN gender TYPE VARCHAR(20),
    ADD COLUMN IF NOT EXISTS phone VARCHAR(20);

DROP INDEX IF EXISTS ux_users_email;
CREATE UNIQUE INDEX IF NOT EXISTS ux_users_email
    ON users (LOWER(email))
    WHERE deleted_at IS NULL;

CREATE UNIQUE INDEX IF NOT EXISTS ux_users_phone
    ON users (phone)
    WHERE phone IS NOT NULL AND phone <> '' AND deleted_at IS NULL;

-- 2. Rename password_reset -> password_resets (matches models.PasswordReset)
DO $$
BEGIN
    IF to_regclass('public.password_reset') IS NOT NULL
       AND to_regclass('public.password_resets') IS NULL THEN
        ALTER TABLE password_reset RENAME TO password_resets;
    END IF;
END $$;

CREATE INDEX IF NOT EXISTS idx_password_resets_expires_at
    ON password_resets (expires_at);

-- 3. Addresses (matches models.Address -> address_line1 / address_line2)
-- Keep legacy user_addresses until 000012 removes the FK dependency from shipments
CREATE TABLE IF NOT EXISTS addresses (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL,
    full_name VARCHAR(100) NOT NULL,
    phone VARCHAR(20) NOT NULL,
    alt_phone VARCHAR(20),
    address_line1 VARCHAR(255) NOT NULL,
    address_line2 VARCHAR(255),
    landmark VARCHAR(150),
    city VARCHAR(100) NOT NULL,
    state VARCHAR(100) NOT NULL,
    country VARCHAR(100) NOT NULL DEFAULT 'India',
    pincode VARCHAR(15) NOT NULL,
    address_type VARCHAR(20) NOT NULL DEFAULT 'home'
        CHECK (address_type IN ('home', 'work', 'other')),
    latitude NUMERIC(10, 7),
    longitude NUMERIC(10, 7),
    is_default BOOLEAN NOT NULL DEFAULT false,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at TIMESTAMPTZ,
    CONSTRAINT fk_addresses_user_v2 FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_addresses_user_id
    ON addresses (user_id) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_addresses_pincode
    ON addresses (pincode) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_addresses_is_default
    ON addresses (is_default) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_addresses_deleted_at
    ON addresses (deleted_at);
CREATE UNIQUE INDEX IF NOT EXISTS ux_addresses_single_default
    ON addresses (user_id) WHERE is_default = true AND deleted_at IS NULL;

DROP TRIGGER IF EXISTS addresses_updated_at ON addresses;
CREATE TRIGGER addresses_updated_at
    BEFORE UPDATE ON addresses
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- 4. Banners & banner_images
ALTER TABLE banners
    ADD COLUMN IF NOT EXISTS name VARCHAR(255) NOT NULL DEFAULT '';
UPDATE banners SET name = title WHERE name = '' AND title IS NOT NULL;
ALTER TABLE banners ALTER COLUMN title DROP NOT NULL;

ALTER TABLE banners DROP CONSTRAINT IF EXISTS fk_banners_users;
ALTER TABLE banners
    ADD CONSTRAINT fk_banners_users FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE RESTRICT;

ALTER TABLE banner_images DROP CONSTRAINT IF EXISTS fk_banner_user;
ALTER TABLE banner_images
    ADD CONSTRAINT fk_banner_user FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE RESTRICT;

CREATE INDEX IF NOT EXISTS idx_banners_type ON banners (type);
CREATE INDEX IF NOT EXISTS idx_banners_start_date ON banners (start_date);
CREATE INDEX IF NOT EXISTS idx_banners_end_date ON banners (end_date);
CREATE INDEX IF NOT EXISTS idx_banners_deleted_at ON banners (deleted_at);
CREATE INDEX IF NOT EXISTS idx_banner_images_sort_order ON banner_images (sort_order);
CREATE INDEX IF NOT EXISTS idx_banner_images_deleted_at ON banner_images (deleted_at);

-- 5. Brands, categories, attribute_types, attribute_values audit columns
ALTER TABLE brands
    ADD COLUMN IF NOT EXISTS created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    ADD COLUMN IF NOT EXISTS updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ;
CREATE INDEX IF NOT EXISTS idx_brands_deleted_at ON brands (deleted_at);

DROP TRIGGER IF EXISTS brands_updated_at ON brands;
CREATE TRIGGER brands_updated_at
    BEFORE UPDATE ON brands
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE categories
    ADD COLUMN IF NOT EXISTS updated_at TIMESTAMPTZ NOT NULL DEFAULT now();

DROP TRIGGER IF EXISTS categories_updated_at ON categories;
CREATE TRIGGER categories_updated_at
    BEFORE UPDATE ON categories
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE attribute_types
    ADD COLUMN IF NOT EXISTS created_at TIMESTAMPTZ NOT NULL DEFAULT now();

ALTER TABLE attribute_values
    ADD COLUMN IF NOT EXISTS created_at TIMESTAMPTZ NOT NULL DEFAULT now();

-- 6. Products: base_price -> BIGINT paise, status -> VARCHAR(20), soft-delete slug
ALTER TABLE products
    ALTER COLUMN base_price TYPE BIGINT USING ROUND(base_price * 100)::BIGINT,
    ALTER COLUMN short_description DROP NOT NULL;

ALTER TABLE products ALTER COLUMN status DROP DEFAULT;
ALTER TABLE products ALTER COLUMN status TYPE VARCHAR(20) USING status::TEXT;
ALTER TABLE products ALTER COLUMN status SET DEFAULT 'draft';

ALTER TABLE products DROP CONSTRAINT IF EXISTS products_slug_key;
ALTER TABLE products DROP CONSTRAINT IF EXISTS fk_products_users;
ALTER TABLE products
    ADD CONSTRAINT fk_products_users FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE RESTRICT;

CREATE INDEX IF NOT EXISTS idx_products_name ON products (name);
CREATE INDEX IF NOT EXISTS idx_products_deleted_at ON products (deleted_at);

-- 7. Product variants: price -> BIGINT paise, Shiprocket dimensions, GST & soft delete
ALTER TABLE product_variants
    ALTER COLUMN price TYPE BIGINT USING ROUND(price * 100)::BIGINT;

ALTER TABLE product_variants ALTER COLUMN discount_percent DROP DEFAULT;
ALTER TABLE product_variants
    ALTER COLUMN discount_percent TYPE NUMERIC(5, 2)
    USING COALESCE(discount_percent, 0)::NUMERIC(5, 2);
ALTER TABLE product_variants ALTER COLUMN discount_percent SET DEFAULT 0;

ALTER TABLE product_variants
    ADD COLUMN IF NOT EXISTS weight_grams INT NOT NULL DEFAULT 0 CHECK (weight_grams >= 0),
    ADD COLUMN IF NOT EXISTS length_cm NUMERIC(8, 2) NOT NULL DEFAULT 0 CHECK (length_cm >= 0),
    ADD COLUMN IF NOT EXISTS breadth_cm NUMERIC(8, 2) NOT NULL DEFAULT 0 CHECK (breadth_cm >= 0),
    ADD COLUMN IF NOT EXISTS height_cm NUMERIC(8, 2) NOT NULL DEFAULT 0 CHECK (height_cm >= 0),
    ADD COLUMN IF NOT EXISTS hsn_code VARCHAR(20),
    ADD COLUMN IF NOT EXISTS tax_rate_percent NUMERIC(5, 2) NOT NULL DEFAULT 0
        CHECK (tax_rate_percent >= 0 AND tax_rate_percent <= 100),
    ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ;

ALTER TABLE product_variants DROP CONSTRAINT IF EXISTS product_variants_slug_key;
CREATE UNIQUE INDEX IF NOT EXISTS ux_product_variants_slug_active
    ON product_variants (slug)
    WHERE slug IS NOT NULL AND deleted_at IS NULL;

DROP INDEX IF EXISTS ux_default_variant_per_product;
CREATE UNIQUE INDEX IF NOT EXISTS ux_default_variant_per_product
    ON product_variants (product_id)
    WHERE is_default = true AND deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_product_variants_status ON product_variants (status);
CREATE INDEX IF NOT EXISTS idx_product_variants_deleted_at ON product_variants (deleted_at);

DROP TRIGGER IF EXISTS product_variants_updated_at ON product_variants;
CREATE TRIGGER product_variants_updated_at
    BEFORE UPDATE ON product_variants
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- 8. Product images: soft-delete aware primary image index
DROP INDEX IF EXISTS ux_product_primary_image;
CREATE UNIQUE INDEX IF NOT EXISTS ux_product_primary_image
    ON product_images (variant_id)
    WHERE is_primary = true AND deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_product_images_variant_id ON product_images (variant_id);
CREATE INDEX IF NOT EXISTS idx_product_images_deleted_at ON product_images (deleted_at);

-- 9. Carts & cart_items
ALTER TABLE carts DROP CONSTRAINT IF EXISTS carts_user_id_key;

ALTER TABLE cart_items
    ADD COLUMN IF NOT EXISTS created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    ADD COLUMN IF NOT EXISTS updated_at TIMESTAMPTZ NOT NULL DEFAULT now();

DROP TRIGGER IF EXISTS cart_items_updated_at ON cart_items;
CREATE TRIGGER cart_items_updated_at
    BEFORE UPDATE ON cart_items
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- 10. Wishlists & wishlist_items
UPDATE wishlists SET name = 'My Wishlist' WHERE name IS NULL;
ALTER TABLE wishlists ALTER COLUMN name SET NOT NULL;

ALTER TABLE wishlist_items
    ADD COLUMN IF NOT EXISTS created_at TIMESTAMPTZ NOT NULL DEFAULT now();
UPDATE wishlist_items SET created_at = added_at WHERE added_at IS NOT NULL;
ALTER TABLE wishlist_items
    ALTER COLUMN product_id DROP NOT NULL,
    ALTER COLUMN added_price DROP NOT NULL;

CREATE INDEX IF NOT EXISTS idx_wishlist_items_created_at ON wishlist_items (created_at);
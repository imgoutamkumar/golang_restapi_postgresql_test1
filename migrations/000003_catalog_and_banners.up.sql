-- 1. Sellers (matches models.Seller; supports future multi-vendor scaling)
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

CREATE UNIQUE INDEX IF NOT EXISTS ux_sellers_user_id ON sellers (user_id) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX IF NOT EXISTS ux_sellers_store_name ON sellers (store_name) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX IF NOT EXISTS ux_sellers_slug ON sellers (slug) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX IF NOT EXISTS ux_sellers_gstin
    ON sellers (gstin) WHERE gstin IS NOT NULL AND gstin <> '' AND deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_sellers_is_verified ON sellers (is_verified);
CREATE INDEX IF NOT EXISTS idx_sellers_is_active ON sellers (is_active);
CREATE INDEX IF NOT EXISTS idx_sellers_deleted_at ON sellers (deleted_at);

DROP TRIGGER IF EXISTS sellers_updated_at ON sellers;
CREATE TRIGGER sellers_updated_at
    BEFORE UPDATE ON sellers FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- 2. Brands
CREATE TABLE IF NOT EXISTS brands (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name VARCHAR(100) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at TIMESTAMPTZ
);

CREATE UNIQUE INDEX IF NOT EXISTS ux_brands_name ON brands (LOWER(name)) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_brands_deleted_at ON brands (deleted_at);

DROP TRIGGER IF EXISTS brands_updated_at ON brands;
CREATE TRIGGER brands_updated_at
    BEFORE UPDATE ON brands FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- 3. Categories
CREATE TABLE IF NOT EXISTS categories (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name VARCHAR(100) NOT NULL,
    parent_id UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at TIMESTAMPTZ,
    CONSTRAINT fk_categories_parent FOREIGN KEY (parent_id) REFERENCES categories(id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX IF NOT EXISTS ux_categories_root_name
    ON categories (LOWER(name)) WHERE parent_id IS NULL AND deleted_at IS NULL;
CREATE UNIQUE INDEX IF NOT EXISTS ux_categories_child_name
    ON categories (parent_id, LOWER(name)) WHERE parent_id IS NOT NULL AND deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_categories_parent_id ON categories (parent_id);
CREATE INDEX IF NOT EXISTS idx_categories_deleted_at ON categories (deleted_at);

DROP TRIGGER IF EXISTS categories_updated_at ON categories;
CREATE TRIGGER categories_updated_at
    BEFORE UPDATE ON categories FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- 4. Attribute types & values
CREATE TABLE IF NOT EXISTS attribute_types (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name VARCHAR(50) NOT NULL UNIQUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS attribute_values (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    attribute_type_id UUID NOT NULL,
    value VARCHAR(100) NOT NULL,
    meta_info VARCHAR(100),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT uq_attr_type_value UNIQUE (attribute_type_id, value),
    CONSTRAINT fk_attr_values_type FOREIGN KEY (attribute_type_id) REFERENCES attribute_types(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_attr_values_type_id ON attribute_values (attribute_type_id);

-- 5. Products (matches models.Product; base_price in BIGINT paise)
CREATE TABLE IF NOT EXISTS products (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name VARCHAR(150) NOT NULL,
    brand_id UUID NOT NULL,
    category_id UUID NOT NULL,
    seller_id UUID,
    description TEXT,
    short_description VARCHAR(500),
    base_price BIGINT NOT NULL CHECK (base_price >= 0),
    currency CHAR(3) NOT NULL DEFAULT 'INR',
    status VARCHAR(20) NOT NULL DEFAULT 'draft',
    is_returnable BOOLEAN NOT NULL DEFAULT true,
    return_window_days INT NOT NULL DEFAULT 7 CHECK (return_window_days >= 0),
    is_cod_available BOOLEAN NOT NULL DEFAULT true,
    average_rating NUMERIC(3, 2) NOT NULL DEFAULT 0,
    rating_count INT NOT NULL DEFAULT 0,
    created_by UUID NOT NULL,
    details JSONB NOT NULL DEFAULT '{}'::jsonb,
    slug VARCHAR(160),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at TIMESTAMPTZ,
    CONSTRAINT fk_products_brand FOREIGN KEY (brand_id) REFERENCES brands(id) ON DELETE RESTRICT,
    CONSTRAINT fk_products_category FOREIGN KEY (category_id) REFERENCES categories(id) ON DELETE RESTRICT,
    CONSTRAINT fk_products_seller FOREIGN KEY (seller_id) REFERENCES sellers(id) ON DELETE RESTRICT,
    CONSTRAINT fk_products_created_by FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX IF NOT EXISTS ux_products_slug_active
    ON products (slug) WHERE slug IS NOT NULL AND slug <> '' AND deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_products_name ON products (name);
CREATE INDEX IF NOT EXISTS idx_products_brand_id ON products (brand_id);
CREATE INDEX IF NOT EXISTS idx_products_category_id ON products (category_id);
CREATE INDEX IF NOT EXISTS idx_products_seller_id ON products (seller_id);
CREATE INDEX IF NOT EXISTS idx_products_status ON products (status);
CREATE INDEX IF NOT EXISTS idx_products_created_by ON products (created_by);
CREATE INDEX IF NOT EXISTS idx_products_deleted_at ON products (deleted_at);

DROP TRIGGER IF EXISTS products_updated_at ON products;
CREATE TRIGGER products_updated_at
    BEFORE UPDATE ON products FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- 6. Product variants (matches models.ProductVariant; price in BIGINT paise + Shiprocket/GST dims)
CREATE TABLE IF NOT EXISTS product_variants (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    product_id UUID NOT NULL,
    sku VARCHAR(100) NOT NULL,
    price BIGINT NOT NULL CHECK (price >= 0),
    discount_percent NUMERIC(5, 2) NOT NULL DEFAULT 0
        CHECK (discount_percent >= 0 AND discount_percent <= 100),
    is_default BOOLEAN NOT NULL DEFAULT false,
    stock INT NOT NULL DEFAULT 0 CHECK (stock >= 0),
    status VARCHAR(20) NOT NULL DEFAULT 'active',
    weight_grams INT NOT NULL DEFAULT 0 CHECK (weight_grams >= 0),
    length_cm NUMERIC(8, 2) NOT NULL DEFAULT 0 CHECK (length_cm >= 0),
    breadth_cm NUMERIC(8, 2) NOT NULL DEFAULT 0 CHECK (breadth_cm >= 0),
    height_cm NUMERIC(8, 2) NOT NULL DEFAULT 0 CHECK (height_cm >= 0),
    hsn_code VARCHAR(20),
    tax_rate_percent NUMERIC(5, 2) NOT NULL DEFAULT 0
        CHECK (tax_rate_percent >= 0 AND tax_rate_percent <= 100),
    slug VARCHAR(120),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at TIMESTAMPTZ,
    CONSTRAINT fk_product_variants_product FOREIGN KEY (product_id) REFERENCES products(id) ON DELETE CASCADE
);

CREATE UNIQUE INDEX IF NOT EXISTS ux_product_variants_sku
    ON product_variants (sku) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX IF NOT EXISTS ux_product_variants_slug
    ON product_variants (slug) WHERE slug IS NOT NULL AND slug <> '' AND deleted_at IS NULL;
CREATE UNIQUE INDEX IF NOT EXISTS ux_default_variant_per_product
    ON product_variants (product_id) WHERE is_default = true AND deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_variants_product_id ON product_variants (product_id);
CREATE INDEX IF NOT EXISTS idx_variants_status ON product_variants (status);
CREATE INDEX IF NOT EXISTS idx_variants_price ON product_variants (price);
CREATE INDEX IF NOT EXISTS idx_variants_deleted_at ON product_variants (deleted_at);

DROP TRIGGER IF EXISTS product_variants_updated_at ON product_variants;
CREATE TRIGGER product_variants_updated_at
    BEFORE UPDATE ON product_variants FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- 7. Variant attributes (exact match for models.VariantAttribute)
CREATE TABLE IF NOT EXISTS variant_attributes (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    variant_id UUID NOT NULL,
    attribute_value_id UUID NOT NULL,
    CONSTRAINT uq_variant_attr UNIQUE (variant_id, attribute_value_id),
    CONSTRAINT fk_var_attr_variant FOREIGN KEY (variant_id) REFERENCES product_variants(id) ON DELETE CASCADE,
    CONSTRAINT fk_var_attr_value FOREIGN KEY (attribute_value_id) REFERENCES attribute_values(id) ON DELETE RESTRICT
);

CREATE INDEX IF NOT EXISTS idx_var_attr_value_id ON variant_attributes (attribute_value_id);

-- 8. Product images (exact match for models.ProductImage)
CREATE TABLE IF NOT EXISTS product_images (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    variant_id UUID NOT NULL,
    image_url TEXT NOT NULL,
    public_id VARCHAR(255) NOT NULL,
    is_primary BOOLEAN NOT NULL DEFAULT false,
    sort_order INT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at TIMESTAMPTZ,
    CONSTRAINT fk_product_images_variant FOREIGN KEY (variant_id) REFERENCES product_variants(id) ON DELETE CASCADE
);

CREATE UNIQUE INDEX IF NOT EXISTS ux_product_primary_image
    ON product_images (variant_id) WHERE is_primary = true AND deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_product_images_variant_id ON product_images (variant_id);
CREATE INDEX IF NOT EXISTS idx_product_images_deleted_at ON product_images (deleted_at);

DROP TRIGGER IF EXISTS product_images_updated_at ON product_images;
CREATE TRIGGER product_images_updated_at
    BEFORE UPDATE ON product_images FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- 9. Banners & banner images (exact match for models.Banner / models.BannerImage)
CREATE TABLE IF NOT EXISTS banners (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name VARCHAR(255) NOT NULL,
    type VARCHAR(50) NOT NULL,
    is_active BOOLEAN NOT NULL DEFAULT true,
    start_date TIMESTAMPTZ,
    end_date TIMESTAMPTZ,
    created_by UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at TIMESTAMPTZ,
    CONSTRAINT fk_banners_created_by FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE RESTRICT
);

CREATE INDEX IF NOT EXISTS idx_banners_type ON banners (type);
CREATE INDEX IF NOT EXISTS idx_banners_is_active ON banners (is_active);
CREATE INDEX IF NOT EXISTS idx_banners_start_date ON banners (start_date);
CREATE INDEX IF NOT EXISTS idx_banners_end_date ON banners (end_date);
CREATE INDEX IF NOT EXISTS idx_banners_deleted_at ON banners (deleted_at);

DROP TRIGGER IF EXISTS banners_updated_at ON banners;
CREATE TRIGGER banners_updated_at
    BEFORE UPDATE ON banners FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE IF NOT EXISTS banner_images (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    banner_id UUID NOT NULL,
    image_url TEXT NOT NULL,
    public_id VARCHAR(255) NOT NULL,
    link_url TEXT,
    title VARCHAR(255),
    description TEXT,
    is_active BOOLEAN NOT NULL DEFAULT true,
    sort_order INT NOT NULL DEFAULT 0,
    created_by UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at TIMESTAMPTZ,
    CONSTRAINT fk_banner_images_banner FOREIGN KEY (banner_id) REFERENCES banners(id) ON DELETE CASCADE,
    CONSTRAINT fk_banner_images_created_by FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE RESTRICT
);

CREATE INDEX IF NOT EXISTS idx_banner_images_banner_id ON banner_images (banner_id);
CREATE INDEX IF NOT EXISTS idx_banner_images_sort_order ON banner_images (sort_order);
CREATE INDEX IF NOT EXISTS idx_banner_images_deleted_at ON banner_images (deleted_at);

DROP TRIGGER IF EXISTS banner_images_updated_at ON banner_images;
CREATE TRIGGER banner_images_updated_at
    BEFORE UPDATE ON banner_images FOR EACH ROW EXECUTE FUNCTION set_updated_at();
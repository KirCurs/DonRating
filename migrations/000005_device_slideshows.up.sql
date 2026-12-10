CREATE TABLE device_slideshows (
    device_id TEXT PRIMARY KEY,
    slideshow_slug TEXT NOT NULL CHECK (slideshow_slug ~ '^[A-Za-z0-9][A-Za-z0-9_-]{0,99}$'),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

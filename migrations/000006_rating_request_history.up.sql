CREATE INDEX rating_requests_device_history
    ON rating_requests (device_id, created_at DESC, id DESC);

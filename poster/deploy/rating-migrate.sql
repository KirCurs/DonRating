BEGIN;
SELECT pg_advisory_xact_lock(782314593);
CREATE TABLE IF NOT EXISTS schema_migrations (version BIGINT PRIMARY KEY, dirty BOOLEAN NOT NULL);
DO $$ BEGIN
  IF EXISTS (SELECT 1 FROM schema_migrations WHERE dirty OR version > 5) THEN
    RAISE EXCEPTION 'RatingDon schema requires migration review';
  END IF;
END $$;
SELECT COALESCE(MAX(version),0) < 1 AS step1,
       COALESCE(MAX(version),0) < 2 AS step2,
       COALESCE(MAX(version),0) < 3 AS step3,
       COALESCE(MAX(version),0) < 4 AS step4,
       COALESCE(MAX(version),0) < 5 AS step5
FROM schema_migrations \gset
\if :step1
\i /migrations/000001_create_ratings.up.sql
\endif
\if :step2
\i /migrations/000002_create_rating_requests.up.sql
\endif
\if :step3
\i /migrations/000003_request_lifecycle.up.sql
\endif
\if :step4
\i /migrations/000004_device_registry.up.sql
\endif
\if :step5
\i /migrations/000005_device_slideshows.up.sql
\endif
DELETE FROM schema_migrations;
INSERT INTO schema_migrations (version,dirty) VALUES (5,false);
COMMIT;

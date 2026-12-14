-- Only runs on a new standalone volume, while PostgreSQL listens on a local socket.
-- The app owns its database for migrations. Bootstrap access stays local to the container.
\getenv app_password POSTGRES_PASSWORD
BEGIN;
ALTER ROLE postgres PASSWORD NULL;
CREATE ROLE ratingdon LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE PASSWORD :'app_password';
ALTER DATABASE ratingdon OWNER TO ratingdon;
REVOKE ALL ON DATABASE ratingdon FROM PUBLIC;
COMMIT;

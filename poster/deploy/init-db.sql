\getenv poster_password POSTER_DB_PASSWORD
\getenv rating_password RATING_DB_PASSWORD
SELECT format('CREATE ROLE donposter LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE PASSWORD %L', :'poster_password') \gexec
SELECT format('CREATE ROLE ratingdon LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE PASSWORD %L', :'rating_password') \gexec
CREATE DATABASE donposter OWNER donposter;
CREATE DATABASE ratingdon OWNER ratingdon;
REVOKE ALL ON DATABASE donposter FROM PUBLIC;
REVOKE ALL ON DATABASE ratingdon FROM PUBLIC;
GRANT CONNECT ON DATABASE donposter TO donposter;
GRANT CONNECT ON DATABASE ratingdon TO ratingdon;

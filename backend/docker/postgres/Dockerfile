# Local and CI database: PostgreSQL 18 + PostGIS 3.6 + pgvector.
# Production uses Amazon RDS for PostgreSQL 18, which ships the same extensions.
FROM postgis/postgis:18-3.6
RUN apt-get update \
 && apt-get install -y --no-install-recommends postgresql-18-pgvector \
 && rm -rf /var/lib/apt/lists/*

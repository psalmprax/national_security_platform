-- Every country's own areas. The first and second administrative levels
-- (states and LGAs in Nigeria; regions and districts in Ghana; counties and
-- sub-counties in Kenya) live in the states and lgas tables, tagged with
-- their country, so each deployment works with its own country's areas.
-- Areas are imported with cmd/geo-import (geoBoundaries or official files)
-- and may be multipolygons (islands, exclaves), hence area_geom.

ALTER TABLE states ADD COLUMN IF NOT EXISTS area_geom GEOMETRY(GEOMETRY, 4326);
ALTER TABLE states ADD COLUMN IF NOT EXISTS centroid GEOMETRY(POINT, 4326);
ALTER TABLE states ADD COLUMN IF NOT EXISTS country STRING NOT NULL DEFAULT 'NG';
ALTER TABLE states ADD COLUMN IF NOT EXISTS source STRING NOT NULL DEFAULT 'seed';
ALTER TABLE states ADD COLUMN IF NOT EXISTS retired BOOL NOT NULL DEFAULT false;

ALTER TABLE lgas ADD COLUMN IF NOT EXISTS area_geom GEOMETRY(GEOMETRY, 4326);
ALTER TABLE lgas ADD COLUMN IF NOT EXISTS country STRING NOT NULL DEFAULT 'NG';
ALTER TABLE lgas ADD COLUMN IF NOT EXISTS source STRING NOT NULL DEFAULT 'seed';
ALTER TABLE lgas ADD COLUMN IF NOT EXISTS retired BOOL NOT NULL DEFAULT false;

UPDATE states SET area_geom = boundary_geom WHERE area_geom IS NULL AND boundary_geom IS NOT NULL;
UPDATE states SET centroid = ST_PointOnSurface(area_geom) WHERE centroid IS NULL AND area_geom IS NOT NULL;
UPDATE lgas SET area_geom = boundary_geom WHERE area_geom IS NULL AND boundary_geom IS NOT NULL;

CREATE INDEX IF NOT EXISTS states_area_idx ON states USING GIST (area_geom);
CREATE INDEX IF NOT EXISTS lgas_area_idx ON lgas USING GIST (area_geom);
CREATE INDEX IF NOT EXISTS states_centroid_idx ON states USING GIST (centroid);
CREATE INDEX IF NOT EXISTS lgas_country_idx ON lgas (country, retired);

-- Names are unique within a country, not across the world (Plateau is a
-- state in Nigeria and a department in Benin).
DROP INDEX IF EXISTS states@states_name_key CASCADE;
CREATE UNIQUE INDEX IF NOT EXISTS states_country_name_key ON states (country, name);

-- A country's own outline, when the deployment loads an official one; the
-- built-in Natural Earth outline is used otherwise.
CREATE TABLE IF NOT EXISTS geo_outlines (
    country STRING PRIMARY KEY,
    outline GEOMETRY(GEOMETRY, 4326) NOT NULL,
    source STRING NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Safety scores per second-level area, for the deployment's country.
DROP VIEW IF EXISTS lga_safety_scores;
CREATE VIEW lga_safety_scores AS
WITH alert_stats AS (
  SELECT
    l.id as lga_id,
    COUNT(a.id) as incident_count,
    AVG(a.severity_score) as avg_severity,
    COUNT(CASE WHEN a.created_at > NOW() - INTERVAL '7 days' THEN 1 END) as recent_incidents,
    COUNT(CASE WHEN a.status = 'RESOLVED' THEN 1 END) as resolved_count
  FROM lgas l
  LEFT JOIN alerts a ON ST_Intersects(a.location, l.area_geom)
  WHERE NOT l.retired AND (a.created_at > NOW() - INTERVAL '30 days' OR a.id IS NULL)
  GROUP BY l.id
),
prev_stats AS (
  SELECT
    l.id as lga_id,
    COUNT(a.id) as prev_incident_count,
    AVG(a.severity_score) as prev_avg_severity
  FROM lgas l
  LEFT JOIN alerts a ON ST_Intersects(a.location, l.area_geom)
  WHERE NOT l.retired AND (a.created_at BETWEEN NOW() - INTERVAL '60 days' AND NOW() - INTERVAL '30 days' OR a.id IS NULL)
  GROUP BY l.id
)
SELECT
  l.id as lga_id,
  l.name as lga_name,
  l.code as lga_code,
  s.name as state_name,
  s.code as state_code,
  l.country as country,
  COALESCE(ast.incident_count, 0) as incident_count,
  COALESCE(ast.avg_severity, 0.0) as avg_severity,
  COALESCE(ast.recent_incidents, 0) as recent_incidents,
  COALESCE(ast.resolved_count, 0) as resolved_count,
  GREATEST(0.0, LEAST(100.0,
    100.0 - (
      COALESCE(ast.incident_count, 0)::FLOAT * 2.0 +
      COALESCE(ast.avg_severity, 0.0)::FLOAT * 5.0 +
      COALESCE(ast.recent_incidents, 0)::FLOAT * 3.0 -
      COALESCE(ast.resolved_count, 0)::FLOAT * 1.0
    )
  ))::INTEGER as safety_score,
  CASE
    WHEN COALESCE(prev.prev_incident_count, 0) = 0 THEN 0
    ELSE (
      (prev.prev_incident_count::FLOAT - COALESCE(ast.incident_count, 0)::FLOAT) /
      prev.prev_incident_count::FLOAT * 100.0
    )::INTEGER
  END as trend_pct,
  CASE
    WHEN (100.0 - (COALESCE(ast.incident_count, 0)::FLOAT * 2.0 + COALESCE(ast.avg_severity, 0.0)::FLOAT * 5.0)) >= 80.0 THEN 'very_safe'
    WHEN (100.0 - (COALESCE(ast.incident_count, 0)::FLOAT * 2.0 + COALESCE(ast.avg_severity, 0.0)::FLOAT * 5.0)) >= 60.0 THEN 'safe'
    WHEN (100.0 - (COALESCE(ast.incident_count, 0)::FLOAT * 2.0 + COALESCE(ast.avg_severity, 0.0)::FLOAT * 5.0)) >= 40.0 THEN 'moderate_risk'
    WHEN (100.0 - (COALESCE(ast.incident_count, 0)::FLOAT * 2.0 + COALESCE(ast.avg_severity, 0.0)::FLOAT * 5.0)) >= 20.0 THEN 'high_risk'
    ELSE 'critical_risk'
  END as risk_level,
  CASE
    WHEN COALESCE(ast.incident_count, 0) = 0 THEN 100
    ELSE (COALESCE(ast.resolved_count, 0)::FLOAT / NULLIF(ast.incident_count, 0)::FLOAT * 100.0)::INTEGER
  END as resolution_rate_pct,
  NOW() as calculated_at
FROM lgas l
LEFT JOIN states s ON l.state_id = s.id
LEFT JOIN alert_stats ast ON l.id = ast.lga_id
LEFT JOIN prev_stats prev ON l.id = prev.lga_id
WHERE NOT l.retired
ORDER BY safety_score ASC, incident_count DESC;

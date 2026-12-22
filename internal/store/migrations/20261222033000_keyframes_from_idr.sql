SET LOCAL lock_timeout = '30s';
SET LOCAL client_connection_check_interval = '10s';
UPDATE "item_sources" SET "probed_at" = NULL
WHERE "probed_at" IS NOT NULL
  AND lower("path") LIKE '%.mkv'
  AND "id" IN (SELECT "item_source_id" FROM "keyframe_indexes")
  AND "id" IN (SELECT "item_source_id" FROM "media_streams" WHERE "kind" = 'Video' AND lower("codec") IN ('h264', 'hevc'));

-- One active gateway identity can only belong to one node. Never rewrite data
-- to resolve collisions: inspect and reconcile duplicates before upgrading.
CREATE UNIQUE INDEX IF NOT EXISTS nodes_active_uid_unique
    ON nodes (UPPER(REPLACE(esp32_uid, ':', '')))
    WHERE uninstalled_at IS NULL AND esp32_uid IS NOT NULL AND esp32_uid <> '';

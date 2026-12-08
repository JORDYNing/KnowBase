DO $$ BEGIN RAISE NOTICE '[Migration 000124] Adding tenants.assistant_config...'; END $$;

-- Workspace setting of the Gamelib assistant: display name and the highest
-- access level a member may pick.
ALTER TABLE tenants ADD COLUMN IF NOT EXISTS assistant_config JSONB;

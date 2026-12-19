-- +goose Up
ALTER TABLE user_profiles ADD COLUMN defaults_initialized BOOLEAN NOT NULL DEFAULT FALSE;
UPDATE user_profiles SET defaults_initialized = TRUE;

-- +goose Down
ALTER TABLE user_profiles DROP COLUMN defaults_initialized;

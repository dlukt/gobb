-- +goose Up
ALTER TABLE user_profiles ADD COLUMN defaults_initialized INTEGER NOT NULL DEFAULT 0;
UPDATE user_profiles SET defaults_initialized = 1;

-- +goose Down
ALTER TABLE user_profiles DROP COLUMN defaults_initialized;

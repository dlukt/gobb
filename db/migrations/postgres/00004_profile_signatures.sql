-- +goose Up
ALTER TABLE user_profiles ADD COLUMN signature_html TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE user_profiles DROP COLUMN signature_html;

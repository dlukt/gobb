-- +goose Up
INSERT INTO admin_locks (name) VALUES ('settings');

-- +goose Down
DELETE FROM admin_locks WHERE name = 'settings';

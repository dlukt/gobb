-- +goose Up
CREATE UNIQUE INDEX idx_groups_name_nocase ON groups (name COLLATE NOCASE);

-- +goose Down
DROP INDEX idx_groups_name_nocase;

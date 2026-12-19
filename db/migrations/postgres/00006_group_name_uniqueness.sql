-- +goose Up
CREATE UNIQUE INDEX idx_groups_name_lower ON groups (LOWER(name));

-- +goose Down
DROP INDEX idx_groups_name_lower;

-- +goose Up
CREATE TABLE auth_users (
 id TEXT PRIMARY KEY,
 email TEXT NOT NULL UNIQUE,
 password_hash TEXT NOT NULL,
 created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
-- Old homework rows remain in a separate, inaccessible legacy namespace.
ALTER TABLE budgets ADD COLUMN user_id TEXT NOT NULL DEFAULT 'legacy';
ALTER TABLE budgets DROP CONSTRAINT budgets_category_key;
ALTER TABLE budgets ADD CONSTRAINT budgets_user_category_key UNIQUE(user_id, category);
ALTER TABLE expenses ADD COLUMN user_id TEXT NOT NULL DEFAULT 'legacy';
CREATE INDEX expenses_user_date_idx ON expenses(user_id,date);

-- +goose Down
-- Retain user data: refuse rollback if categories would collide.
ALTER TABLE budgets DROP CONSTRAINT budgets_user_category_key;
ALTER TABLE budgets ADD CONSTRAINT budgets_category_key UNIQUE(category);
ALTER TABLE expenses DROP COLUMN user_id;
ALTER TABLE budgets DROP COLUMN user_id;
DROP TABLE auth_users;

ALTER TABLE bookmarks ADD COLUMN title_next_try_at TEXT;
ALTER TABLE bookmarks ADD COLUMN title_tries INTEGER NOT NULL DEFAULT 0;
ALTER TABLE bookmarks DROP COLUMN title_tried_at;

ALTER TABLE bookmarks ADD COLUMN title_tried_at TEXT;
ALTER TABLE bookmarks DROP COLUMN title_tries;
ALTER TABLE bookmarks DROP COLUMN title_next_try_at;

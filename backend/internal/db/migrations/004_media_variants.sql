-- Generated image variants and dimensions for uploaded media.
ALTER TABLE media_files ADD COLUMN width          INTEGER NOT NULL DEFAULT 0;
ALTER TABLE media_files ADD COLUMN height         INTEGER NOT NULL DEFAULT 0;
ALTER TABLE media_files ADD COLUMN thumb_filename TEXT    NOT NULL DEFAULT '';
ALTER TABLE media_files ADD COLUMN og_filename    TEXT    NOT NULL DEFAULT '';

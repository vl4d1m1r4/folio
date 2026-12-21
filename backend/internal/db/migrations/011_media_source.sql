ALTER TABLE media_files ADD COLUMN source_key TEXT;
CREATE UNIQUE INDEX idx_media_files_source_key ON media_files(source_key) WHERE source_key IS NOT NULL;

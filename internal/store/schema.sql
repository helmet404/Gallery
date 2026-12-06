CREATE TABLE users (
  id INTEGER PRIMARY KEY,
  username TEXT NOT NULL UNIQUE COLLATE NOCASE,
  pass_hash TEXT NOT NULL,
  is_admin INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL
);

CREATE TABLE sessions (
  token_hash TEXT PRIMARY KEY,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  expires_at INTEGER NOT NULL,
  created_at INTEGER NOT NULL
);

CREATE TABLE media (
  id INTEGER PRIMARY KEY,
  sha256 TEXT NOT NULL,
  kind TEXT NOT NULL,                       -- image | video
  ext TEXT NOT NULL,
  mime TEXT NOT NULL DEFAULT '',
  orig_name TEXT NOT NULL DEFAULT '',
  size INTEGER NOT NULL DEFAULT 0,
  width INTEGER NOT NULL DEFAULT 0,
  height INTEGER NOT NULL DEFAULT 0,
  duration REAL NOT NULL DEFAULT 0,
  fps REAL NOT NULL DEFAULT 0,
  vcodec TEXT NOT NULL DEFAULT '',
  acodec TEXT NOT NULL DEFAULT '',
  container TEXT NOT NULL DEFAULT '',
  animated INTEGER NOT NULL DEFAULT 0,
  direct_play INTEGER NOT NULL DEFAULT 0,   -- original is browser playable
  has_web INTEGER NOT NULL DEFAULT 0,       -- transcoded web copy exists
  is_live INTEGER NOT NULL DEFAULT 0,       -- still image that has a live video
  live_video_id INTEGER,
  live_of INTEGER,                          -- hidden companion video -> image id
  hidden INTEGER NOT NULL DEFAULT 0,
  title TEXT NOT NULL DEFAULT '',
  description TEXT NOT NULL DEFAULT '',
  taken_at INTEGER,                         -- unix seconds, camera wall clock treated as UTC
  sort_ts INTEGER NOT NULL,                 -- COALESCE(taken_at, created_at)
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  lat REAL,
  lon REAL,
  camera TEXT NOT NULL DEFAULT '',
  rating INTEGER NOT NULL DEFAULT 0,
  favorite INTEGER NOT NULL DEFAULT 0,
  exif_json TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'processing', -- processing | ready | failed
  error TEXT NOT NULL DEFAULT '',
  source_id INTEGER,                        -- edited-from
  trashed_at INTEGER,
  batch_id TEXT NOT NULL DEFAULT '',
  content_id TEXT NOT NULL DEFAULT '',      -- Apple live photo content identifier
  ocr_text TEXT NOT NULL DEFAULT '',
  ai_status TEXT NOT NULL DEFAULT 'none',   -- none | queued | done | failed
  owner_id INTEGER
);
CREATE INDEX media_timeline ON media(hidden, trashed_at, sort_ts DESC, id DESC);
CREATE INDEX media_sha ON media(sha256);
CREATE INDEX media_batch ON media(batch_id) WHERE batch_id <> '';
CREATE INDEX media_content_id ON media(content_id) WHERE content_id <> '';
CREATE INDEX media_source ON media(source_id) WHERE source_id IS NOT NULL;

CREATE TABLE albums (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  parent_id INTEGER REFERENCES albums(id) ON DELETE SET NULL,
  cover_id INTEGER,
  sort TEXT NOT NULL DEFAULT 'manual',
  sort_dir TEXT NOT NULL DEFAULT 'asc',
  created_at INTEGER NOT NULL
);

CREATE TABLE album_items (
  album_id INTEGER NOT NULL REFERENCES albums(id) ON DELETE CASCADE,
  media_id INTEGER NOT NULL REFERENCES media(id) ON DELETE CASCADE,
  position INTEGER NOT NULL DEFAULT 0,
  added_at INTEGER NOT NULL,
  PRIMARY KEY (album_id, media_id)
);
CREATE INDEX album_items_media ON album_items(media_id);

CREATE TABLE tags (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL UNIQUE COLLATE NOCASE
);

CREATE TABLE media_tags (
  media_id INTEGER NOT NULL REFERENCES media(id) ON DELETE CASCADE,
  tag_id INTEGER NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
  source TEXT NOT NULL DEFAULT 'user',      -- user | ai
  confidence REAL NOT NULL DEFAULT 1,
  PRIMARY KEY (media_id, tag_id)
);
CREATE INDEX media_tags_tag ON media_tags(tag_id);

CREATE TABLE people (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL DEFAULT '',
  centroid BLOB,                            -- sum of face embeddings (float32 LE)
  n INTEGER NOT NULL DEFAULT 0,
  cover_face_id INTEGER,
  hidden INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE faces (
  id INTEGER PRIMARY KEY,
  media_id INTEGER NOT NULL REFERENCES media(id) ON DELETE CASCADE,
  x REAL NOT NULL, y REAL NOT NULL, w REAL NOT NULL, h REAL NOT NULL,
  score REAL NOT NULL DEFAULT 0,
  embedding BLOB,
  person_id INTEGER REFERENCES people(id) ON DELETE SET NULL
);
CREATE INDEX faces_media ON faces(media_id);
CREATE INDEX faces_person ON faces(person_id);

CREATE TABLE media_embeddings (
  media_id INTEGER PRIMARY KEY REFERENCES media(id) ON DELETE CASCADE,
  model TEXT NOT NULL DEFAULT '',
  vec BLOB NOT NULL
);

CREATE TABLE jobs (
  id INTEGER PRIMARY KEY,
  type TEXT NOT NULL,                       -- ingest | transcode | edit | ai
  media_id INTEGER,
  payload TEXT NOT NULL DEFAULT '{}',
  status TEXT NOT NULL DEFAULT 'queued',    -- queued | running | done | failed
  progress REAL NOT NULL DEFAULT 0,
  error TEXT NOT NULL DEFAULT '',
  attempts INTEGER NOT NULL DEFAULT 0,
  priority INTEGER NOT NULL DEFAULT 0,
  run_after INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  started_at INTEGER,
  finished_at INTEGER
);
CREATE INDEX jobs_queue ON jobs(status, type, priority DESC, id);

CREATE VIRTUAL TABLE media_fts USING fts5(
  title, description, name, tags, ocr,
  tokenize = 'unicode61 remove_diacritics 2',
  prefix = '2 3'
);

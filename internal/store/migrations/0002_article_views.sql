CREATE TABLE IF NOT EXISTS article_views (
    article_id text   PRIMARY KEY,
    count      bigint NOT NULL DEFAULT 0 CHECK (count >= 0)
);

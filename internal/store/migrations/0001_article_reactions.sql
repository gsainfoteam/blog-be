CREATE TABLE IF NOT EXISTS article_reactions (
    article_id text   NOT NULL,
    type       text   NOT NULL,
    count      bigint NOT NULL DEFAULT 0 CHECK (count >= 0),
    PRIMARY KEY (article_id, type)
);

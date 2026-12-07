CREATE SCHEMA IF NOT EXISTS media;

CREATE TABLE IF NOT EXISTS media.mediafile_data (
    id integer PRIMARY KEY,
    mimetype varchar(255),
    data bytea
);

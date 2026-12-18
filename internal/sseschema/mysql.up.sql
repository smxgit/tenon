-- Table of the sse relay (tenon add sse-relay): the events of every
-- instance, kept sse.retention. Times are Unix milliseconds.
CREATE TABLE tenon_events (
	id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
	topic VARCHAR(128) NOT NULL,
	name VARCHAR(64) NOT NULL,
	data MEDIUMTEXT NOT NULL,
	origin VARCHAR(32) NOT NULL,
	created_at BIGINT NOT NULL
);
CREATE INDEX tenon_events_created ON tenon_events (created_at);

-- 0.3: how many revisions of each object were pruned (older than 6 months, beyond its last 20). A device that is deleted and comes
-- back keeps counting from there: an old edit can't pass as a new one.
CREATE TABLE revisiones_podadas (objeto TEXT NOT NULL, objeto_id TEXT NOT NULL, n INTEGER NOT NULL, PRIMARY KEY (objeto, objeto_id)) STRICT;

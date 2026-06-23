-- Cortex schema v4: vector embeddings for hybrid search. Idempotent.
-- Requires the pgvector extension (image: pgvector/pgvector:pg16).
-- nomic-embed-text produces 768-dimensional vectors.

CREATE EXTENSION IF NOT EXISTS vector;

ALTER TABLE commits   ADD COLUMN IF NOT EXISTS embedding vector(768);
ALTER TABLE knowledge ADD COLUMN IF NOT EXISTS embedding vector(768);

-- HNSW indexes for cosine similarity. Cheap on small tables, scale well.
CREATE INDEX IF NOT EXISTS commits_embedding_idx
    ON commits   USING hnsw (embedding vector_cosine_ops);
CREATE INDEX IF NOT EXISTS knowledge_embedding_idx
    ON knowledge USING hnsw (embedding vector_cosine_ops);

-- +goose Up
ALTER TABLE trace_model ADD COLUMN tokens_total INTEGER CHECK (tokens_total >= 0);
ALTER TABLE trace_model ADD COLUMN tokens_uncached_in INTEGER CHECK (tokens_uncached_in >= 0);
ALTER TABLE trace_model ADD COLUMN tokens_cache_read INTEGER CHECK (tokens_cache_read >= 0);
ALTER TABLE trace_model ADD COLUMN tokens_cache_write INTEGER CHECK (tokens_cache_write >= 0);
ALTER TABLE trace_model ADD COLUMN tokens_reasoning INTEGER CHECK (tokens_reasoning >= 0);
ALTER TABLE trace_model ADD COLUMN cost_total REAL CHECK (cost_total >= 0);
ALTER TABLE trace_model ADD COLUMN metadata TEXT;
ALTER TABLE trace_model ADD COLUMN cost_breakdown TEXT;

-- +goose Down
ALTER TABLE trace_model DROP COLUMN cost_breakdown;
ALTER TABLE trace_model DROP COLUMN metadata;
ALTER TABLE trace_model DROP COLUMN cost_total;
ALTER TABLE trace_model DROP COLUMN tokens_reasoning;
ALTER TABLE trace_model DROP COLUMN tokens_cache_write;
ALTER TABLE trace_model DROP COLUMN tokens_cache_read;
ALTER TABLE trace_model DROP COLUMN tokens_uncached_in;
ALTER TABLE trace_model DROP COLUMN tokens_total;

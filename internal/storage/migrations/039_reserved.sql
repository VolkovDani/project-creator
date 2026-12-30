-- Local builds used 039 for the independent creation-order work (#428).
-- Do not reuse its number: both fresh and existing schemas need cache migration 040.
-- Any future creation-order migration must handle already-created indexes.
SELECT 1;

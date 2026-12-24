-- Attributes are now always labels; normalize any legacy relation rows.
UPDATE attributes SET kind = 'label' WHERE kind = 'relation';

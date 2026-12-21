-- An entity is tainted when something outside its change set (the admin,
-- another set) changed it between two of the set's writes: the set's before
-- snapshot no longer describes only the set's own work, so undo refuses it.
ALTER TABLE change_set_entities ADD COLUMN tainted INTEGER NOT NULL DEFAULT 0;

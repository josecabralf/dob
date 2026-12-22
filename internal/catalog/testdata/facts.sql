-- Describe a schema with one line for each column, constraint, index, and type.
-- A partition repeats the constraints and indexes of its parent, so only its columns count.
CREATE TEMP VIEW schemas AS
SELECT oid, nspname FROM pg_namespace WHERE nspname !~ '^pg_' AND nspname <> 'information_schema';

CREATE TEMP VIEW tables AS
SELECT c.oid, nspname || '.' || relname AS name, relispartition
FROM pg_class c JOIN schemas s ON s.oid = relnamespace WHERE relkind IN ('r', 'p');

CREATE FUNCTION pg_temp.columns(relation oid, numbers int2[]) RETURNS text LANGUAGE sql AS $$
    SELECT string_agg(coalesce(attname, '()'), ',' ORDER BY position)
    FROM unnest(numbers) WITH ORDINALITY u(number, position)
    LEFT JOIN pg_attribute ON attrelid = relation AND attnum = number AND number > 0
$$;

CREATE FUNCTION pg_temp.action(event text, code "char") RETURNS text LANGUAGE sql AS $$
    SELECT CASE code WHEN 'a' THEN '' ELSE ' on ' || event || ' ' ||
        (CASE code WHEN 'c' THEN 'cascade' WHEN 'n' THEN 'set null' WHEN 'r' THEN 'restrict' ELSE 'set default' END) END
$$;

SELECT concat_ws('|', 'column', t.name, row_number() OVER (PARTITION BY t.oid ORDER BY attnum), attname,
    format_type(atttypid, atttypmod), CASE WHEN attnotnull THEN 'not null' ELSE '' END,
    CASE WHEN attidentity = 'a' THEN 'identity always' WHEN attidentity = 'd' THEN 'identity by default'
        WHEN attgenerated <> '' THEN 'generated' WHEN atthasdef THEN 'default' ELSE '' END)
FROM pg_attribute JOIN tables t ON t.oid = attrelid
WHERE attnum > 0 AND NOT attisdropped;

SELECT concat_ws('|', CASE contype WHEN 'p' THEN 'primary key' WHEN 'u' THEN 'unique' ELSE 'foreign key' END,
    t.name, conname, pg_temp.columns(conrelid, conkey),
    coalesce((SELECT name FROM tables WHERE oid = confrelid) || '(' || pg_temp.columns(confrelid, confkey) || ')' ||
        pg_temp.action('delete', confdeltype) || pg_temp.action('update', confupdtype), ''))
FROM pg_constraint JOIN tables t ON t.oid = conrelid
WHERE contype IN ('p', 'u', 'f') AND NOT relispartition
    AND (contype <> 'f' OR conparentid = 0); -- Postgres adds a copy for each partition of the referenced table

SELECT concat_ws('|', 'check', t.name, conname,
    coalesce((SELECT string_agg(attname, ',' ORDER BY attname COLLATE "C")
        FROM pg_attribute WHERE attrelid = conrelid AND attnum = ANY (conkey)), ''), '')
FROM pg_constraint JOIN tables t ON t.oid = conrelid
WHERE contype = 'c' AND NOT relispartition;

SELECT concat_ws('|', 'index', t.name, i.relname, amname, CASE WHEN indisunique THEN 'unique' ELSE '' END,
    pg_temp.columns(indrelid, (indkey::int2[])[0:indnkeyatts - 1]), CASE WHEN indpred IS NULL THEN '' ELSE 'where' END)
FROM pg_index JOIN tables t ON t.oid = indrelid JOIN pg_class i ON i.oid = indexrelid JOIN pg_am a ON a.oid = i.relam
WHERE NOT t.relispartition
    AND NOT EXISTS (SELECT FROM pg_constraint WHERE conindid = indexrelid AND contype IN ('p', 'u'));

SELECT concat_ws('|', 'enum', nspname || '.' || typname,
    (SELECT string_agg(enumlabel, ',' ORDER BY enumsortorder) FROM pg_enum WHERE enumtypid = t.oid))
FROM pg_type t JOIN schemas s ON s.oid = typnamespace WHERE typtype = 'e';

SELECT concat_ws('|', 'domain', nspname || '.' || typname, format_type(typbasetype, typtypmod),
    CASE WHEN typnotnull THEN 'not null' ELSE '' END, CASE WHEN typdefault IS NULL THEN '' ELSE 'default' END,
    coalesce((SELECT string_agg(conname, ',' ORDER BY conname COLLATE "C")
        FROM pg_constraint WHERE contypid = t.oid AND contype = 'c'), ''))
FROM pg_type t JOIN schemas s ON s.oid = typnamespace WHERE typtype = 'd';

SELECT concat_ws('|', 'composite', nspname || '.' || typname,
    (SELECT string_agg(attname || ' ' || format_type(atttypid, atttypmod), ',' ORDER BY attnum)
        FROM pg_attribute WHERE attrelid = c.oid AND NOT attisdropped))
FROM pg_type t JOIN schemas s ON s.oid = typnamespace JOIN pg_class c ON c.oid = typrelid WHERE relkind = 'c';

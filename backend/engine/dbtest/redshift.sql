-- What Redshift has and PostgreSQL does not, for the tests to run its SQL without an account.
-- This proves the numbers and the grammar that they share, and not the server itself.
CREATE FUNCTION dateadd(unit text, count integer, day timestamp) RETURNS timestamp IMMUTABLE LANGUAGE sql AS
	$$ SELECT day + count * CASE unit WHEN 'quarter' THEN interval '3 months' ELSE ('1 ' || unit)::interval END $$;
CREATE FUNCTION datediff(unit text, first date, last date) RETURNS bigint IMMUTABLE LANGUAGE sql AS $$
	SELECT CASE unit
		WHEN 'day' THEN (last - first)::bigint
		WHEN 'month' THEN ((extract(year FROM last) - extract(year FROM first)) * 12 + extract(month FROM last) - extract(month FROM first))::bigint
		WHEN 'year' THEN (extract(year FROM last) - extract(year FROM first))::bigint
	END $$;
CREATE FUNCTION convert_timezone(source text, target text, moment timestamp) RETURNS timestamp IMMUTABLE LANGUAGE sql AS
	$$ SELECT (moment AT TIME ZONE source) AT TIME ZONE target $$;
-- What is no JSON is null instead of an error, which the last argument asks for.
CREATE FUNCTION json_extract_path_text(document text, first text, quiet boolean) RETURNS text IMMUTABLE LANGUAGE plpgsql AS
	$$ BEGIN RETURN json_extract_path_text(document::json, first); EXCEPTION WHEN others THEN RETURN NULL; END $$;
CREATE FUNCTION json_extract_path_text(document text, first text, second text, quiet boolean) RETURNS text IMMUTABLE LANGUAGE plpgsql AS
	$$ BEGIN RETURN json_extract_path_text(document::json, first, second); EXCEPTION WHEN others THEN RETURN NULL; END $$;
CREATE VIEW svv_tables AS SELECT * FROM information_schema.tables;
CREATE VIEW svv_columns AS SELECT * FROM information_schema.columns;

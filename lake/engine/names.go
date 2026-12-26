package engine

import "strings"

// What a statement may have. Whatever is new in another version of DuckDB is refused until
// somebody adds it here: a test tells which functions changed.

// nodes are the kinds of clause and of expression.
var nodes = set(`
	ARRAY_CONSTRUCTOR ARRAY_EXTRACT ARRAY_SLICE BASE_TABLE CASE_EXPR COLLATE COLUMN_REF
	COMPARE_BETWEEN COMPARE_DISTINCT_FROM COMPARE_EQUAL COMPARE_GREATERTHAN
	COMPARE_GREATERTHANOREQUALTO COMPARE_IN COMPARE_LESSTHAN COMPARE_LESSTHANOREQUALTO
	COMPARE_NOTEQUAL COMPARE_NOT_DISTINCT_FROM CONJUNCTION_AND CONJUNCTION_OR DESCENDING
	DISTINCT_MODIFIER EMPTY EXPRESSION_LIST FUNCTION GROUPING_FUNCTION JOIN LAMBDA LIMIT_MODIFIER
	OPERATOR_CAST OPERATOR_COALESCE OPERATOR_IS_NOT_NULL OPERATOR_IS_NULL OPERATOR_NOT OPERATOR_TRY
	ORDER_DEFAULT ORDER_MODIFIER PIVOT POSITIONAL_REFERENCE RECURSIVE_CTE_NODE SELECT_NODE
	SET_OPERATION_NODE STAR STRUCT_EXTRACT SUBQUERY TABLE_FUNCTION TYPE VALUE_CONSTANT
	VALUE_PARAMETER WINDOW_AGGREGATE WINDOW_CUME_DIST WINDOW_FILL WINDOW_FIRST_VALUE WINDOW_LAG
	WINDOW_LAST_VALUE WINDOW_LEAD WINDOW_NTH_VALUE WINDOW_NTILE WINDOW_PERCENT_RANK WINDOW_RANK
	WINDOW_RANK_DENSE WINDOW_ROW_NUMBER
`)

// fields are the parts that a node may have.
var fields = set(`
	aggregate_handling aggregates alias aliases arg_orders arguments at_clause case_checks catalog
	catalog_name child children class collation column column_name_alias column_names columns
	comparison_type condition cte_map cte_name default_expr delim_flipped distinct
	distinct_on_targets duplicate_eliminated_columns else_expr end end_expr entries error
	exclude_clause exclude_list expected_names expected_types export_state expr expression filter
	filter_expr from_table function function_name group_expressions group_sets groups
	has_ignore_nulls having id identifier ignore_nulls include_nulls index input is_implicit
	is_legacy_function_call is_null is_operator is_percentage join_type key key_targets kind left
	lhs limit limit_type literal lower map materialized method modifiers name named_param_map
	nearest_approx nearest_count nearest_order_type node null_order offset offset_expr order_bys
	orders partitions path payload_aggregates pivot_enum pivot_expressions pivots
	qualified_exclude_list qualified_name qualify query_location query_location_length query_node
	ranking_expression ref_type relation_name rename_list repeatable replace_list right sample
	sample_rate sample_size schema schema_name seed select_list setop_all setop_type source
	star_expr start start_expr statements subquery subquery_type syntax_type table table_name text
	then_expr try_cast type type_expr type_info type_name union_all unpivot_names upper
	using_columns value values when_expr where_clause with_ordinality
`)

// tableFunctions make rows out of their arguments, and read nothing.
var tableFunctions = set(`generate_series range unnest`)

// fileColumns say in which file a row is.
var fileColumns = set(`file_index file_row_number filename`)

var types = set(`
	bigint bit blob bool boolean bpchar bytea char date datetime dec decimal double float float4
	float8 hugeint int int1 int2 int4 int8 int16 int32 int64 int128 integer integral interval json
	list array long map nvarchar numeric real short signed smallint string struct text time
	timestamp timestamp_ms timestamp_ns timestamp_s timestamp_us timestamptz tinyint ubigint
	uhugeint uinteger usmallint utinyint uuid varbinary varchar
`, "timestamp with time zone", "time with time zone")

// functions compute a value from others. None of them reads a file, a setting, a sequence or
// another statement, waits, or writes.
var functions = set(`
	!~~ !~~* % & && * ** + - ->> / // < <-> << <= <@ = > >= >> @ @> ^ ^@ | || ~ ~~ ~~* ~~~ !=

	abs acos add asin atan atan2 cbrt ceil ceiling cos cot degrees divide even exp factorial fdiv
	floor fmod gcd greatest greatest_common_divisor isfinite isinf isnan lcm least
	least_common_multiple ln log log10 log2 mod multiply pi pow power radians random round
	round_even roundbankers sign sin sqrt subtract tan trunc xor

	array_to_string ascii bit_length char_length character_length chr concat concat_ws contains
	damerau_levenshtein ends_with format hash ilike_escape instr jaccard jaro_similarity
	jaro_winkler_similarity lcase left length levenshtein like_escape lower lpad ltrim md5
	nfc_normalize not_ilike_escape not_like_escape octet_length ord overlay position prefix printf
	regexp_escape regexp_extract regexp_extract_all regexp_full_match regexp_matches regexp_replace
	regexp_split_to_array replace reverse right rpad rtrim sha256 split split_part starts_with
	str_split string_split string_split_regex string_to_array strip_accents strlen strpos substr
	substring suffix translate trim ucase unicode upper url_decode url_encode

	age century current_date current_localtime current_localtimestamp date_add date_diff date_part
	date_sub date_trunc datediff datepart datesub datetrunc day dayname dayofmonth dayofweek
	dayofyear days_in_month decade epoch epoch_ms epoch_ns epoch_us era get_current_time
	get_current_timestamp hour isodow isoyear julian last_day make_date make_time make_timestamp
	make_timestamptz microsecond millennium millisecond minute month monthname now quarter second
	strftime strptime time_bucket timezone timezone_hour timezone_minute to_days to_hours
	to_microseconds to_milliseconds to_minutes to_months to_quarters to_seconds to_timestamp
	to_weeks to_years today transaction_timestamp try_strptime week weekday weekofyear year yearweek

	constant_or_null gen_random_uuid if nullif switch typeof uuid

	apply array_contains array_extract array_filter array_length array_slice array_transform
	cardinality element_at filter flatten generate_series len list_aggregate list_append list_avg
	list_concat list_contains list_distinct list_extract list_filter list_has_all list_has_any
	list_max list_min list_position list_reduce list_reverse list_reverse_sort list_slice list_sort
	list_sum list_transform list_unique list_value list_zip map map_contains map_entries map_extract
	map_from_entries map_keys map_values range row struct_concat struct_extract struct_extract_at
	struct_insert struct_pack struct_update unnest

	json_array_length json_contains json_exists json_extract json_extract_string json_keys json_type
	json_valid json_value list_apply

	any_value approx_count_distinct approx_quantile arbitrary arg_max arg_max_null arg_min
	arg_min_null argmax argmin array_agg avg bit_and bit_or bit_xor bool_and bool_or corr count
	count_if count_star countif covar_pop covar_samp entropy favg first fsum geomean geometric_mean
	group_concat histogram kahan_sum kurtosis kurtosis_pop last list listagg mad max max_by mean
	median min min_by mode product quantile quantile_cont quantile_disc regr_avgx regr_avgy
	regr_count regr_intercept regr_r2 regr_slope regr_sxx regr_sxy regr_syy reservoir_quantile sem
	skewness stddev stddev_pop stddev_samp string_agg sum sum_no_overflow sumkahan var_pop var_samp
	variance wavg weighted_avg

	cume_dist dense_rank fill first_value lag last_value lead nth_value ntile percent_rank rank
	rank_dense row_number
`)

// set has each word, and the names that have spaces.
func set(words string, spaced ...string) map[string]bool {
	names := map[string]bool{}
	for _, name := range spaced {
		names[name] = true
	}
	for word := range strings.FieldsSeq(words) {
		names[word] = true
	}

	return names
}

package sqlguard

import (
	"strings"
	"testing"
)

func TestValidateSQL_Allowed(t *testing.T) {
	cases := []string{
		"SELECT count() FROM events",
		"select path, count() from pageviews group by path",
		"WITH t AS (SELECT 1) SELECT * FROM t",
		"SHOW TABLES",
		"DESCRIBE events",
		"EXPLAIN PLAN SELECT 1",
		"-- comments before\nSELECT 1",
		"/* block comment */ SELECT * FROM test",
	}

	for _, c := range cases {
		if err := ValidateSQL(c); err != nil {
			t.Errorf("Expected query to pass validation: '%s', got error: %v", c, err)
		}
	}
}

func TestValidateSQL_Blocked(t *testing.T) {
	disallowed := []string{
		"DROP TABLE events",
		"ALTER TABLE events DELETE WHERE 1=1",
		"TRUNCATE TABLE pageviews",
		"INSERT INTO events VALUES (1, 'test')",
		"CREATE TABLE hack (id UInt32)",
		"KILL QUERY WHERE query_id = 'xxx'",
		"SELECT 1; DROP TABLE events;", // Multi-statement injection
		"SELECT 1; DELETE FROM events",
	}

	for _, c := range disallowed {
		if err := ValidateSQL(c); err == nil {
			t.Errorf("Expected query to be blocked: '%s', but it passed", c)
		}
	}
}

func TestValidateSQL_SemicolonInsideQuotes(t *testing.T) {
	// Semicolon inside string literal should be permitted
	valid := "SELECT * FROM events WHERE path = '/search;query=test' AND status = 200"
	if err := ValidateSQL(valid); err != nil {
		t.Errorf("Expected query with semicolon inside quotes to pass, got: %v", err)
	}
}

func TestBindParameters(t *testing.T) {
	sql := "SELECT count() FROM events WHERE path = :path AND status = :status AND flag = :flag"
	params := map[string]string{
		"path":   "/checkout",
		"status": "200",
		"flag":   "true",
	}

	bound, err := BindParameters(sql, params)
	if err != nil {
		t.Fatalf("Failed to bind parameters: %v", err)
	}

	if !strings.Contains(bound, "path = '/checkout'") {
		t.Errorf("Expected escaped path string literal, got: %s", bound)
	}
	if !strings.Contains(bound, "status = 200") {
		t.Errorf("Expected numeric status literal, got: %s", bound)
	}
	if !strings.Contains(bound, "flag = 1") {
		t.Errorf("Expected boolean flag literal 1, got: %s", bound)
	}

	// Test quote escaping injection defense
	injectParams := map[string]string{
		"path": "/evil'; DROP TABLE events; --",
	}
	boundInject, _ := BindParameters("SELECT * FROM events WHERE path = :path", injectParams)
	if !strings.Contains(boundInject, "path = '/evil''; DROP TABLE events; --'") {
		t.Errorf("Expected single quotes to be safely escaped, got: %s", boundInject)
	}
}

func TestClassifyClickHouseError(t *testing.T) {
	// 1. Code 62 Syntax Error
	e1 := ClassifyClickHouseError("Code: 62. DB::Exception: Syntax error: failed at position 10 ('FROM')")
	if e1.Category != CatSyntaxError {
		t.Errorf("Expected CatSyntaxError, got %s", e1.Category)
	}

	// 2. Code 47 Unknown Identifier
	e2 := ClassifyClickHouseError("Code: 47. DB::Exception: Unknown identifier 'unknown_field' in table 'events'")
	if e2.Category != CatColumnNotFound || !strings.Contains(e2.SummaryZh, "unknown_field") {
		t.Errorf("Expected CatColumnNotFound with identifier name, got: %+v", e2)
	}

	// 3. Code 159 Timeout
	e3 := ClassifyClickHouseError("Code: 159. DB::Exception: Timeout exceeded: max_execution_time 15s")
	if e3.Category != CatTimeoutExceeded {
		t.Errorf("Expected CatTimeoutExceeded, got %s", e3.Category)
	}

	// 4. Code 158 Rows limit
	e4 := ClassifyClickHouseError("Code: 158. DB::Exception: Limit for rows to read exceeded: 5000001 rows")
	if e4.Category != CatScanLimitOver {
		t.Errorf("Expected CatScanLimitOver, got %s", e4.Category)
	}
}

func TestValidateSQL_LexicalAllowed(t *testing.T) {
	allowed := []string{
		"(SELECT 1) UNION ALL (SELECT 2)",
		"((SELECT count() FROM events))",
		"SELECT * FROM events WHERE stage = 'Drop off' AND note = '--promo'",
		"SELECT * FROM events WHERE note = 'foo; DROP TABLE events; # bar'",
		"SELECT url, file, s3_bucket FROM events WHERE url = 'https://loopie.one'",
		"SELECT 1 # clickhouse hash comment ; DROP TABLE events",
		"SELECT 1; -- trailing comment",
	}
	for _, sql := range allowed {
		if err := ValidateSQL(sql); err != nil {
			t.Errorf("Expected query to pass ValidateSQL: %q, got error: %v", sql, err)
		}
	}
}

func TestValidateSQL_LexicalBlocked(t *testing.T) {
	blocked := []string{
		// Extended non-read-only verbs
		"DELETE FROM events WHERE 1=1",
		"UPDATE events SET path = '/x'",
		"SET max_threads = 1",
		"USE system",
		"REPLACE INTO events VALUES (1)",
		"EXCHANGE TABLES a AND b",
		"BACKUP DATABASE default TO Null",
		"RESTORE DATABASE default FROM Null",
		"SELECT * FROM events INTO OUTFILE '/tmp/dump.csv'",
		"(SELECT 1) UNION ALL (DELETE FROM events)",
		"WITH cte AS (SELECT 1) UPDATE events SET x = 1",
		"SELECT 1 # comment\n; DROP TABLE events",
		// Unclosed quotes and comments
		"SELECT 'unclosed",
		`SELECT "unclosed`,
		"SELECT `unclosed",
		"SELECT /* unclosed",
		// Restricted system schemas (including quoted and dotless forms)
		"SELECT * FROM system.users",
		"SELECT * FROM `system`.`users`",
		`SELECT * FROM "SYSTEM"."PROCESSES"`,
		"SELECT * FROM information_schema.tables",
		"SELECT * FROM `information_schema`.`columns`",
		"SHOW TABLES FROM information_schema",
		"SHOW TABLES IN information_schema",
		"SHOW TABLES FROM `information_schema`",
		`SHOW TABLES FROM "SYSTEM"`,
		"DESCRIBE information_schema",
		// External table functions
		"SELECT * FROM url('http://169.254.169.254/latest/meta-data/', 'RawBLOB')",
		"SELECT * FROM URL ('http://evil.example.com')",
		"SELECT * FROM s3('https://bucket.s3.amazonaws.com/key')",
		"SELECT * FROM file('/etc/passwd', 'LineAsString')",
		"SELECT * FROM remote('127.0.0.1:9000', 'default', 'events')",
		"SELECT * FROM remoteSecure('host', 'db', 'tbl')",
		"SELECT * FROM mysql('127.0.0.1:3306', 'db', 'tbl', 'u', 'p')",
		"SELECT * FROM postgresql('127.0.0.1:5432', 'db', 'tbl', 'u', 'p')",
		"SELECT * FROM `url`('http://evil.example.com')",
	}
	for _, sql := range blocked {
		if err := ValidateSQL(sql); err == nil {
			t.Errorf("Expected dangerous/malformed query to be blocked: %q", sql)
		}
	}
}

func TestEscapeSQLLiteral_NumericAndSpecialValues(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"0", "0"},
		{"0.5", "0.5"},
		{"-0.5", "-0.5"},
		{"200", "200"},
		{"-42", "-42"},
		{"00123", "'00123'"},
		{"NaN", "'NaN'"},
		{"Inf", "'Inf'"},
		{"+Inf", "'+Inf'"},
		{"-Inf", "'-Inf'"},
		{"+Infinity", "'+Infinity'"},
		{"-Infinity", "'-Infinity'"},
		{"true", "1"},
		{"false", "0"},
	}
	for _, tc := range cases {
		if got := EscapeSQLLiteral(tc.in); got != tc.want {
			t.Errorf("EscapeSQLLiteral(%q): expected %s, got %s", tc.in, tc.want, got)
		}
	}
}

func TestBindParameters_SinglePassSecurity(t *testing.T) {
	// 1. No second-order substitution regardless of map iteration order
	for iter := 0; iter < 20; iter++ {
		bound, err := BindParameters(
			"SELECT * FROM events WHERE a = :a AND b = :b",
			map[string]string{
				"a": ":b",
				"b": "x'; DROP TABLE events; --",
			},
		)
		if err != nil {
			t.Fatalf("BindParameters failed: %v", err)
		}
		want := "SELECT * FROM events WHERE a = ':b' AND b = 'x''; DROP TABLE events; --'"
		if bound != want {
			t.Fatalf("Second-order injection or mismatch on iter %d:\ngot:  %s\nwant: %s", iter, bound, want)
		}
	}

	// 2. No regex capture expansion ($1/$100/$$)
	boundDollar, err := BindParameters(
		"SELECT * FROM events WHERE path = :p AND ref = {r:String} AND tag = {{ t }}",
		map[string]string{
			"p": "/price/$1/$100/$$",
			"r": "$0$99$$",
			"t": "0.5",
		},
	)
	if err != nil {
		t.Fatalf("BindParameters dollar failed: %v", err)
	}
	wantDollar := "SELECT * FROM events WHERE path = '/price/$1/$100/$$' AND ref = '$0$99$$' AND tag = 0.5"
	if boundDollar != wantDollar {
		t.Fatalf("Dollar expansion corruption:\ngot:  %s\nwant: %s", boundDollar, wantDollar)
	}

	// 3. Skip quotes, comments, and ::Type casts
	boundSkip, err := BindParameters(
		"SELECT ':p' AS lit, \"p\" AS col, `:p` AS bt, id::String FROM events WHERE p = :p -- :p\n# :p\n/* :p */",
		map[string]string{
			"p":      "ok",
			"String": "SHOULD_NOT_REPLACE_CAST",
		},
	)
	if err != nil {
		t.Fatalf("BindParameters skip failed: %v", err)
	}
		wantSkip := "SELECT ':p' AS lit, \"p\" AS col, `:p` AS bt, id::String FROM events WHERE p = 'ok' -- :p\n# :p\n/* :p */"
	if boundSkip != wantSkip {
		t.Fatalf("Quote/comment/cast skipping failed:\ngot:  %s\nwant: %s", boundSkip, wantSkip)
	}
}

func TestValidateSQL_RestrictedTableFunctions(t *testing.T) {
	blockedFuncs := []string{
		"SELECT * FROM url('http://127.0.0.1:8080/leak', 'CSV')",
		"SELECT * FROM urlCluster('default', 'http://127.0.0.1/leak', 'CSV')",
		"SELECT * FROM s3('https://bucket.s3.amazonaws.com/f.parquet')",
		"SELECT * FROM s3Cluster('default', 'https://bucket.s3.amazonaws.com/f.parquet')",
		"SELECT * FROM file('/etc/passwd', 'LineAsString')",
		"SELECT * FROM fileCluster('default', '/etc/passwd', 'LineAsString')",
		"SELECT * FROM hdfs('hdfs://namenode:9000/data')",
		"SELECT * FROM hdfsCluster('default', 'hdfs://namenode:9000/data')",
		"SELECT * FROM executable('cat /etc/passwd', 'TabSeparated', 'line String')",
		"SELECT * FROM jdbc('postgres', 'SELECT 1')",
		"SELECT * FROM odbc('DSN=pg', 'events')",
		"SELECT * FROM sqlite('/tmp/db.sqlite', 'users')",
		"SELECT * FROM mongodb('mongo:27017', 'db', 'users', 'u', 'p')",
		"SELECT * FROM redis('redis:6379', 'key')",
		"SELECT * FROM remote('10.0.0.1', 'db', 'tbl')",
		"SELECT * FROM remoteSecure('10.0.0.1', 'db', 'tbl')",
		"SELECT * FROM cluster('default', 'db', 'tbl')",
		"SELECT * FROM clusterAllReplicas('default', 'db', 'tbl')",
		"SELECT * FROM gcs('https://storage.googleapis.com/b/f')",
		"SELECT * FROM azureBlobStorage('conn', 'container', 'blob')",
		"SELECT * FROM azureBlobStorageCluster('default', 'conn', 'container', 'blob')",
		"SELECT * FROM iceberg('https://bucket/warehouse')",
		"SELECT * FROM deltaLake('https://bucket/delta')",
		"SELECT * FROM hudi('https://bucket/hudi')",
		"SELECT * FROM hive('thrift://metastore:9083', 'db', 'tbl')",
		"SELECT * FROM input('x String')",
		"SELECT * FROM dictionary('my_dict')",
		"SELECT * FROM mysql('127.0.0.1:3306', 'db', 'tbl', 'u', 'p')",
		"SELECT * FROM postgresql('127.0.0.1:5432', 'db', 'tbl', 'u', 'p')",
	}
	for _, q := range blockedFuncs {
		if err := ValidateSQL(q); err == nil {
			t.Errorf("Expected restricted table function query to be blocked: %s", q)
		}
	}
}

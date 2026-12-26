// extensions downloads the extensions of DuckDB that the engine loads, for the version of
// DuckDB that it is linked with. The image has them, so that an installation never does it.
//
//	go run ./extensions <folder>
package main

import (
	"database/sql"
	"log"
	"os"

	_ "github.com/duckdb/duckdb-go/v2"
)

func main() {
	if len(os.Args) != 2 {
		log.Fatal("which folder?")
	}
	if err := os.MkdirAll(os.Args[1], 0o755); err != nil {
		log.Fatal(err)
	}
	db, err := sql.Open("duckdb", "?extension_directory="+os.Args[1])
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	for _, name := range []string{"sqlite", "ducklake", "httpfs"} {
		// DuckDB checks who signed it when it loads it.
		if _, err := db.Exec("INSTALL " + name); err != nil {
			log.Fatal(err)
		}
		if _, err := db.Exec("LOAD " + name); err != nil {
			log.Fatal(err)
		}
	}
}

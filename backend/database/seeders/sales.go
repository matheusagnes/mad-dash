package seeders

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"math/rand/v2"
	"time"

	"go.laravel.com/date"
)

var (
	names  = []string{"Ana", "Bruno", "Carla", "Davi", "Elisa", "Fábio", "Gina", "Hugo", "Iris", "João", "Karen", "Léo", "Márcia", "Nuno", "Olívia", "Paulo"}
	places = []struct {
		country string
		cities  []string
	}{
		{"BR", []string{"São Paulo", "Curitiba", "Recife"}}, {"US", []string{"Austin", "Denver"}},
		{"PT", []string{"Lisboa", "Porto"}}, {"DE", []string{"Berlin"}}, {"AR", []string{"Buenos Aires"}},
	}
	statuses = []string{"paid", "paid", "paid", "pending", "canceled"} // most are paid
)

const (
	customers = 60
	orders    = 900 // without the ones of the days to come
)

// sell writes the sales of the last twelve months. Everything but the dates is the same
// every time.
func sell(ctx context.Context, tx *sql.Tx) error {
	for _, table := range []string{
		"CREATE TABLE customers (id INTEGER PRIMARY KEY, name TEXT NOT NULL, country TEXT NOT NULL, city TEXT)",
		`CREATE TABLE orders (id INTEGER PRIMARY KEY, customer_id INTEGER NOT NULL REFERENCES customers(id),
			status TEXT NOT NULL, total REAL NOT NULL, created_at TEXT NOT NULL)`,
	} {
		if _, err := tx.ExecContext(ctx, table); err != nil {
			return err
		}
	}
	random := rand.New(rand.NewPCG(42, 42))
	for i := range customers {
		place := places[random.IntN(len(places))]
		_, err := tx.ExecContext(ctx, "INSERT INTO customers (name, country, city) VALUES (?, ?, ?)",
			fmt.Sprintf("%s %c.", names[i%len(names)], 'A'+i%26), place.country, place.cities[random.IntN(len(place.cities))])
		if err != nil {
			return err
		}
	}
	today := date.Now(ctx).UTC()
	first := time.Date(today.Year(), today.Month()-11, 1, 0, 0, 0, 0, time.UTC)
	for range orders {
		month := random.IntN(12)
		// The numbers go up and down along the year, so that the charts have a shape.
		total := (40 + 360*random.Float64()) * (1 + 0.4*math.Sin(float64(month)))
		customer, status := 1+random.IntN(customers), statuses[random.IntN(len(statuses))]
		created := first.AddDate(0, month, random.IntN(28))
		if created.After(today) {
			continue // the month of today is not over
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO orders (customer_id, status, total, created_at) VALUES (?, ?, ?, ?)",
			customer, status, math.Round(total*100)/100, created.Format(time.DateOnly))
		if err != nil {
			return err
		}
	}

	return nil
}

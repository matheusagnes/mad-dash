<?php

namespace Tests;

use App\Models\DataSource;
use Illuminate\Foundation\Testing\RefreshDatabase;
use PDO;

/**
 * Base for tests that need a "client database": a REAL temporary SQLite file
 * (the app database stays in-memory). seedSales() fills it with a small sales
 * schema — three quarters of orders, NULLs, unicode and a to-many join — and
 * dataSource() registers a DataSource row pointing at the file.
 */
abstract class ClientDatabaseTestCase extends TestCase
{
    use RefreshDatabase;

    protected string $clientDbPath = '';

    protected ?PDO $clientPdo = null;

    protected function setUp(): void
    {
        parent::setUp();

        $this->clientDbPath = tempnam(sys_get_temp_dir(), 'mdclient').'.sqlite';
        $this->clientPdo = new PDO('sqlite:'.$this->clientDbPath);
        $this->clientPdo->setAttribute(PDO::ATTR_ERRMODE, PDO::ERRMODE_EXCEPTION);
    }

    protected function tearDown(): void
    {
        $this->clientPdo = null;
        @unlink($this->clientDbPath);

        parent::tearDown();
    }

    /** @return array{path:string,pdo:PDO} */
    protected function clientDb(): array
    {
        return ['path' => $this->clientDbPath, 'pdo' => $this->clientPdo];
    }

    /** Sales fixture: customers/orders/order_items across three quarters. */
    protected function seedSales(): void
    {
        $pdo = $this->clientPdo;

        $pdo->exec('CREATE TABLE customers (
            id INTEGER PRIMARY KEY,
            name TEXT NOT NULL,
            country TEXT
        )');
        $pdo->exec('CREATE TABLE orders (
            id INTEGER PRIMARY KEY,
            customer_id INTEGER NOT NULL REFERENCES customers(id),
            order_date TEXT NOT NULL,
            status TEXT,
            total REAL
        )');
        $pdo->exec('CREATE TABLE order_items (
            id INTEGER PRIMARY KEY,
            order_id INTEGER NOT NULL REFERENCES orders(id),
            product TEXT NOT NULL,
            qty INTEGER NOT NULL,
            price REAL
        )');

        // Unicode names + a NULL country.
        $pdo->exec("INSERT INTO customers (id, name, country) VALUES
            (1, 'José Álvarez', 'BR'),
            (2, 'Zoë Müller', 'DE'),
            (3, '田中 太郎', 'JP'),
            (4, 'No Country', NULL)");

        // Orders spanning Q1–Q3 2025, with NULL status/total present.
        $pdo->exec("INSERT INTO orders (id, customer_id, order_date, status, total) VALUES
            (1, 1, '2025-01-15', 'paid', 120.5),
            (2, 1, '2025-02-20', 'paid', 80.0),
            (3, 2, '2025-04-10', 'pending', NULL),
            (4, 3, '2025-05-05', 'paid', 300.75),
            (5, 4, '2025-07-30', NULL, 42.0),
            (6, 2, '2025-08-11', 'refunded', 99.9)");

        // To-many join: several items per order.
        $pdo->exec("INSERT INTO order_items (id, order_id, product, qty, price) VALUES
            (1, 1, 'Café ☕', 2, 30.25),
            (2, 1, 'Filter', 1, 60.0),
            (3, 2, 'Beans', 4, 20.0),
            (4, 3, 'Grinder', 1, 150.0),
            (5, 4, 'Espresso Machine', 1, 300.75),
            (6, 5, 'Mug 🍵', 3, 14.0),
            (7, 6, 'Beans', 2, 49.95)");
    }

    /**
     * Creates a DataSource row pointing at the client SQLite file, scoped to
     * the acting organization (actingAsOrgUser is called if needed).
     */
    protected function dataSource(array $overrides = []): DataSource
    {
        if ($this->organization === null) {
            $this->actingAsOrgUser();
        }

        return DataSource::create(array_merge([
            'name' => 'Client SQLite',
            'engine' => 'sqlite',
            'mode' => 'direct',
            'database' => $this->clientDbPath,
            'read_only' => true,
        ], $overrides));
    }
}

package cli

// The only place the concrete drivers are linked in: each registers itself with db.Register.
import (
	_ "github.com/allanmedeiros71/vanitas/internal/db/mysql"    // registers the mysql driver
	_ "github.com/allanmedeiros71/vanitas/internal/db/postgres" // registers the postgres driver
	_ "github.com/allanmedeiros71/vanitas/internal/db/sqlite"   // registers the sqlite driver
)

package store

import (
	"context"
	"slices"
)

// MigrateBefore is Migrate up to, not including, version: the file an older
// leankg left. Tests of an upgrade build it with this; it swaps the list of
// migrations, so it is not for use beside another Migrate.
func (s *Store) MigrateBefore(ctx context.Context, version int) error {
	all := migrations
	defer func() { migrations = all }()
	migrations = slices.DeleteFunc(slices.Clone(all), func(m migration) bool { return m.version >= version })
	return s.Migrate(ctx)
}

# golang_restapi_postgresql_test1
e-commerce restapi using go, gin, gorm, postgresql, golang-migrate.



# create all migration files just paste these
make migrate-up
make migration-version       # Expect: 9 (not dirty)
make migrate-down N=9        # Proves every .down.sql reverses cleanly
make migrate-up
make migration-version       # Expect: 9 (not dirty)

#
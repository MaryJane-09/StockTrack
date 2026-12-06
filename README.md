# StockTrack

A small inventory management application for schools and organisations.

## Current stack

- **Backend:** Go and `net/http`
- **Database:** PostgreSQL hosted on Supabase
- **Database driver:** pgx v5
- **Local configuration:** environment variables loaded with godotenv

## Current functionality

- Connects to the Supabase PostgreSQL database through a connection pool.
- Provides a basic home route and database health check.
- Creates inventory items.
- Lists active inventory items.
- Uses PostgreSQL constraints to protect quantity and relationship integrity.

Borrowing, returns, stock adjustments, authentication and the frontend are not implemented yet.

## Project setup

1. Install Go.
2. Create a Supabase project and obtain its PostgreSQL Session Pooler URI.
3. Copy `.env.example` to `.env`.
4. Set `DATABASE_URL` in `.env` to your private connection URI.
5. In the Supabase SQL Editor, run [migrations/001_init.sql](migrations/001_init.sql).
6. Install dependencies and start the server:

```powershell
go mod tidy
go run .
```

The server starts at [http://localhost:8080](http://localhost:8080).

## Environment variables

| Variable | Purpose |
|---|---|
| `DATABASE_URL` | PostgreSQL connection URI |

Never commit the real `.env` file. The repository contains only a placeholder in `.env.example`.

## API

### Health check

`GET /health`

Returns the application status and checks the database connection.

### List active items

`GET /api/items`

Returns an array of active inventory items.

### Create an item

`POST /api/items`

Example JSON body:

```json
{
  "name": "Laptop",
  "quantity": 10
}
```

The server trims the item name, rejects an empty name or negative quantity, and stores the initial total and available quantities with the same value. PostgreSQL generates the item's UUID.

## Important security note

The current API does not include user authentication or authorisation. Do not expose write operations publicly or deploy this version for real inventory data until access control and the remaining safeguards are implemented.

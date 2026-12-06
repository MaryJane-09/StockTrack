# StockTrack

A small inventory management application for schools and organisations.

## Stack

- **Backend:** Go and `net/http`
- **Database:** PostgreSQL hosted on Supabase
- **Database driver:** pgx v5
- **Local configuration:** environment variables loaded with godotenv

## Features

- Dashboard totals for active item types, available units, borrowed units, low-stock items, and active borrowing records.
- Create and search inventory items.
- Register and list students.
- Record item borrowing and partial or full returns.
- Restock inventory and remove damaged available units.
- Archive items after all borrowed units have been returned.
- Database transactions and row locks protect stock changes from concurrent borrowing and returns.
- PostgreSQL constraints protect quantity and relationship integrity.

Borrowing is only allowed when at least 3 units will remain available. Exactly 3 remaining units is allowed. Low stock means 3 or fewer available units; zero is reported as out of stock.

## Frontend

The frontend is built with plain HTML, CSS, and JavaScript and is served by the Go application. No separate Node.js or frontend development server is required.

- `web/index.html` contains the application structure.
- `web/assets/styles.css` contains the responsive dashboard styling.
- `web/assets/app.js` handles navigation, forms, and API requests.

Start the Go server and open [http://localhost:8080](http://localhost:8080) to use the interface.

## Setup

1. Install Go.
2. Create a Supabase project and obtain its PostgreSQL Session Pooler URI.
3. Copy `.env.example` to `.env`.
4. Set `DATABASE_URL` in `.env` to your private connection URI.
5. In the Supabase SQL Editor, run the files in the `migrations` folder in numerical order:
   - `001_init.sql`
   - `002_student_names.sql`
6. Install dependencies and start the server:

```powershell
go mod tidy
go test ./...
go run .
```

The server starts at [http://localhost:8080](http://localhost:8080).

## Environment variables

| Variable | Purpose |
|---|---|
| `DATABASE_URL` | PostgreSQL connection URI |

Never commit the real `.env` file. The repository contains only a placeholder in `.env.example`.

## API

All request and response bodies use JSON.

| Method | Endpoint | Purpose |
|---|---|---|
| GET | `/health` | Check application and database health |
| GET | `/api/dashboard` | Retrieve dashboard totals |
| GET | `/api/items` | List active items |
| GET | `/api/items?search=laptop` | Search active items by name |
| POST | `/api/items` | Create an item |
| POST | `/api/items/{id}/restock` | Add new stock |
| POST | `/api/items/{id}/damage` | Remove damaged available stock |
| POST | `/api/items/{id}/archive` | Archive an item with no outstanding loans |
| GET | `/api/students` | List students |
| POST | `/api/students` | Register a student |
| GET | `/api/borrow-records` | List all borrowing records |
| GET | `/api/borrow-records?status=active` | List records with outstanding units |
| GET | `/api/borrow-records?status=returned` | List fully returned records |
| POST | `/api/borrow-records` | Record a borrowing |
| POST | `/api/borrow-records/{id}/return` | Record a partial or full return |

### Create an item

`POST /api/items`

```json
{
  "name": "Laptop",
  "quantity": 10
}
```

### Register a student

`POST /api/students`

```json
{
  "name": "Demo Student"
}
```

The response contains the student's generated UUID. Use that UUID when creating a borrowing record.

### Borrow an item

`POST /api/borrow-records`

```json
{
  "student_id": "STUDENT_UUID",
  "item_id": "ITEM_UUID",
  "quantity": 2
}
```

The API rejects non-positive quantities, unknown students or items, insufficient stock, and any borrowing that would leave fewer than 3 available units.

### Return borrowed units

`POST /api/borrow-records/BORROW_RECORD_UUID/return`

```json
{
  "quantity": 1
}
```

Partial returns are supported. A return cannot exceed the outstanding quantity.

### Restock or remove damaged units

Both endpoints accept a positive quantity:

```json
{
  "quantity": 5
}
```

Restocking increases total and available quantities. Removing damaged stock decreases both, and cannot remove units that are currently borrowed.

## Security note

This MVP does not include user authentication or role-based authorisation. Keep it local or use demo data only. Do not expose its write endpoints publicly or use it for real inventory until access control and deployment safeguards are added.

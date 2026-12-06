# Stockra

A school inventory management application for schools and educational organisations.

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
- Organisation workspace data model, with organisation ownership for users, inventory, students, and borrowing records.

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
4. Set `DATABASE_URL` in `.env` to your private connection URI. If this database does not yet have an administrator, also set `ADMIN_BOOTSTRAP_NAME`, `ADMIN_BOOTSTRAP_EMAIL`, and a private `ADMIN_BOOTSTRAP_PASSWORD` of at least 12 characters.
5. In the Supabase SQL Editor, run the files in the `migrations` folder in numerical order:
   - `001_init.sql`
   - `002_student_names.sql`
   - `003_auth.sql`
   - `004_organization_workspaces.sql`
6. Install dependencies and start the server:

```powershell
go mod tidy
go test ./...
go run .
```

The local server starts at [http://localhost:8080](http://localhost:8080).

**Migration note:** `004_organization_workspaces.sql` adds organisation ownership and membership records. Existing users, inventory, students, and borrowing records are assigned to a legacy workspace named **My School** so existing data relationships are preserved. This migration is the database foundation for organisation-aware registration and access enforcement; do not treat it alone as a completed multi-tenant release.

## Environment variables

| Variable | Purpose |
|---|---|
| `DATABASE_URL` | PostgreSQL connection URI |
| `APP_ENV` | Set to `production` on Render to enable Secure cookies and trust the `CF-Connecting-IP` client address header |
| `ADMIN_BOOTSTRAP_NAME` | Full name for the first administrator; used only when no admin account exists |
| `ADMIN_BOOTSTRAP_EMAIL` | Email address for the first administrator |
| `ADMIN_BOOTSTRAP_PASSWORD` | Initial administrator password; must contain at least 12 characters |
| `PORT` | HTTP port; hosting platforms such as Render provide this automatically |

The bootstrap variables are ignored after an administrator account exists. Keep them private and never commit their values. Never commit the real `.env` file.

## Hosting on Render

Stockra can run as a Go web service on Render.

1. Create a new **Web Service** and connect the `MaryJane-09/StockTrack` repository on the `feature/stockra-organisation-workspaces` branch while testing this work, or `main` for the stable release.
2. Select **Go** as the runtime.
3. Use this build command:

```sh
go build -tags netgo -ldflags '-s -w' -o app
```

4. Use this start command:

```sh
./app
```

5. Add these environment variables in the Render dashboard:
   - `DATABASE_URL`: your Supabase PostgreSQL connection URI.
   - `APP_ENV`: `production`.
   - `ADMIN_BOOTSTRAP_NAME`: the first administrator's name.
   - `ADMIN_BOOTSTRAP_EMAIL`: the first administrator's email.
   - `ADMIN_BOOTSTRAP_PASSWORD`: a private password with at least 12 characters.

Render supplies `PORT`; the server binds to `0.0.0.0` and uses that value. On first startup, Stockra creates the administrator only if the database does not already contain an admin account. After setup, the bootstrap values are ignored. Sign in through the Stockra login page; do not reuse shared demo credentials.

## Suggested demo walkthrough

Use demo data for a short walkthrough:

1. Start the server and open the Stockra dashboard.
2. Show the Overview dashboard and its current inventory and borrowing totals.
3. In Inventory, add an item such as **Demo Laptop** with a quantity of **10**.
4. In Students, register **Demo Student**.
5. In Borrowing, record a loan of **2 Demo Laptops** for Demo Student. The app keeps at least 3 units available.
6. Record a return of **1** to demonstrate a partial return. Show that the record remains active and the outstanding quantity is 1.
7. Return the final unit. Show that the record becomes complete and available stock returns to 10.
8. Return to Overview to show the updated totals.

If time allows, demonstrate restocking and recording damaged stock from the Inventory page. Use a separate demo item if you want to show archiving, because archived items are removed from the active inventory list.

## API

All request and response bodies use JSON.

| Method | Endpoint | Purpose |
|---|---|---|
| GET | `/health` | Check application and database health |
| POST | `/auth/login` | Sign in with an individual account |
| GET | `/auth/me` | Retrieve the signed-in account |
| POST | `/auth/logout` | Revoke the current session |
| POST | `/auth/password` | Change the signed-in account password and revoke all sessions |
| GET | `/api/users` | List staff accounts (admin only) |
| POST | `/api/users` | Create a staff account (admin only) |
| PATCH | `/api/users/{id}/status` | Enable or disable a staff account (admin only) |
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

## Accounts and permissions

Stockra currently uses individual email/password accounts. There is no public registration page yet: the first administrator is created from the private bootstrap environment variables, and administrators create staff accounts from the Team page. Organisation-aware registration and request-level tenant enforcement are the next implementation steps; the organisation migration does not by itself make the current API safe for multiple schools.

| Action | Admin | Staff |
|---|---:|---:|
| View dashboard and inventory | Yes | Yes |
| Register students | Yes | Yes |
| Record borrowings and returns | Yes | Yes |
| Add inventory items | Yes | No |
| Restock or record damaged stock | Yes | No |
| Archive inventory items | Yes | No |
| Create, disable and reactivate staff accounts | Yes | No |

Permissions are checked by the backend; hiding controls in the browser is only a usability layer. Passwords are stored as PBKDF2-HMAC-SHA256 hashes. Sessions use random opaque tokens stored as hashes in PostgreSQL, HttpOnly session cookies, and CSRF checks for state-changing requests. Sessions expire after 12 hours. Sign-in attempts are throttled at 10 attempts for the same email/client-IP pair and 60 attempts per client IP in a rolling 15-minute window. The database reservation is serialized per client IP so simultaneous requests cannot all pass the limit check. On Render, the application reads the client address from Cloudflare's `CF-Connecting-IP` header, which Cloudflare overwrites for public Render web services; local development uses the direct connection address. Users can change their own password; doing so revokes all existing sessions.

For the PostgreSQL-backed authentication integration tests, set `TEST_DATABASE_URL` to a disposable PostgreSQL database. The tests create and remove an isolated schema. GitHub Actions runs these tests against PostgreSQL 16. Use HTTPS in production and keep bootstrap credentials private. This project is still an MVP; do not use it to store sensitive student information or rely on it as a fully audited school information system.

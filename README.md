# Stockra

Stockra is a multi-organisation inventory management application. Schools, businesses, healthcare providers, warehouses, nonprofits and other organisations can register their own workspace and manage reusable assets and consumable stock.

## Product model

Each organisation has its own private workspace, inventory, people directory, transactions and team. An account created by the public registration form becomes the first Admin for that organisation.

- **Admin:** manage the organisation's inventory and team; create additional Admin and Staff accounts.
- **Staff:** perform day-to-day work such as registering people, assigning and returning reusable assets, and issuing consumable stock.
- **Reusable assets:** equipment and other items that are assigned or borrowed and later returned.
- **Consumable stock:** items that are issued, used or distributed; issued quantities permanently reduce on-hand stock.

Organisations are isolated by institution-scoped API queries. Borrowing and stock-issue records also have composite database foreign keys that ensure linked items and people belong to the same organisation.

## Stack

- **Backend:** Go and `net/http`
- **Database:** PostgreSQL hosted on Supabase
- **Database driver:** pgx v5
- **Frontend:** HTML, CSS and JavaScript
- **Hosting:** Render

## Main capabilities

- Public organisation registration and individual sign-in/sign-out.
- Separate organisation workspaces and Admin/Staff memberships.
- Create additional Admin and Staff accounts within an organisation.
- Manage reusable assets and consumable stock.
- Register people who may receive or be assigned items.
- Assign and return reusable assets, including partial returns.
- Issue consumable stock to a person or record unassigned stock usage.
- Restock inventory, record damaged quantities and archive items.
- Dashboard totals scoped to the signed-in organisation.
- Server-side sessions, hashed password storage, CSRF checks, and login/registration attempt throttling.

## Local setup

1. Install Go.
2. Create a Supabase project and obtain its PostgreSQL Session Pooler URI.
3. Copy `.env.example` to `.env`.
4. Set `DATABASE_URL` to your private PostgreSQL connection URI.
5. In the Supabase SQL Editor, run the migrations in numerical order:
   - `001_init.sql`
   - `002_student_names.sql`
   - `003_auth.sql`
   - `004_multi_tenant_inventory.sql`
6. Install dependencies and run the tests:
   
```powershell
go mod tidy
go test ./...
go vet ./...
```

7. Start the server:

```powershell
go run .
```

Open [http://localhost:8080/register](http://localhost:8080/register) to create an organisation, or [http://localhost:8080/login](http://localhost:8080/login) to sign in.

## Existing Stockra data

Migration `004_multi_tenant_inventory.sql` preserves the current school-focused data in a legacy workspace named **Stockra Workspace**. Existing users become members of that workspace; the `students` table is renamed to the general `people` table and an updatable `students` compatibility view remains for the previous release; existing items are treated as reusable assets; and existing borrowing history is linked to that workspace. Compatibility triggers route old-version inserts for accounts, sessions, items, people and borrow records to the legacy workspace while the new application is being deployed. Do not delete the legacy workspace or its records during migration.

Run migration `004` only after `001`, `002` and `003`. It has been designed to be repeatable, but back up the database before applying it to a production database.

Before applying migration `004` to a production database, take a database backup and confirm that migrations `001`, `002` and `003` have already been applied. The compatibility view and triggers support a rolling migration, but after new organisations begin registering, do not roll the application back to a version that does not enforce organisation scoping.

## Environment variables

| Variable | Purpose |
|---|---|
| `DATABASE_URL` | Private PostgreSQL connection URI |
| `APP_ENV` | Set to `production` on Render to enable Secure cookies and trust Render's `CF-Connecting-IP` client address header |
| `PORT` | HTTP port; hosting platforms such as Render provide this automatically |

There is no longer a single global Admin bootstrap account. The first Admin of each organisation is created through that organisation's registration. Keep the database connection URI private and never commit the real `.env` file.

## Render deployment

Stockra can run as a Go web service on Render.

1. Connect the repository `MaryJane-09/StockTrack` to a Render Web Service.
2. Select Go as the runtime.
3. Use this build command:

```sh
go build -tags netgo -ldflags '-s -w' -o app
```

4. Use this start command:

```sh
./app
```

5. Set `DATABASE_URL` to the production Supabase connection URI and set `APP_ENV=production`.

Render supplies `PORT`. The server binds to `0.0.0.0` and uses that value. Apply database migrations before deploying application code that depends on them. In particular, deploy the multi-organisation code only after migration `004_multi_tenant_inventory.sql` has been applied to the target database.

## API

All request and response bodies use JSON. Authenticated endpoints require a valid session cookie. State-changing requests require the CSRF cookie value in the `X-CSRF-Token` header.

| Method | Endpoint | Purpose |
|---|---|---|
| GET | `/health` | Check application and database health |
| GET | `/register` | Organisation registration page |
| POST | `/auth/register` | Create an organisation, its first Admin and a session |
| GET | `/login` | Sign-in page |
| POST | `/auth/login` | Sign in |
| GET | `/auth/me` | Return the current account and organisation |
| POST | `/auth/logout` | Revoke the current session |
| POST | `/auth/password` | Change password and revoke current user's sessions |
| GET | `/api/dashboard` | Organisation-scoped dashboard totals |
| GET | `/api/items` | List reusable assets and consumable stock |
| POST | `/api/items` | Create an item with `item_type=asset` or `item_type=stock` (Admin only) |
| POST | `/api/items/{id}/restock` | Add quantity (Admin only) |
| POST | `/api/items/{id}/damage` | Remove damaged available quantity (Admin only) |
| POST | `/api/items/{id}/archive` | Archive an item with no outstanding assigned assets (Admin only) |
| GET | `/api/people` | List the organisation's people |
| POST | `/api/people` | Add a person |
| GET | `/api/borrow-records` | List reusable-asset assignments and returns |
| POST | `/api/borrow-records` | Assign reusable assets to a person |
| POST | `/api/borrow-records/{id}/return` | Record a partial or full asset return |
| GET | `/api/stock-issues` | List consumable stock issues |
| POST | `/api/stock-issues` | Issue consumable stock and reduce on-hand quantity |
| GET | `/api/users` | List organisation accounts (Admin only) |
| POST | `/api/users` | Create an Admin or Staff account (Admin only) |
| PATCH | `/api/users/{id}/status` | Disable or reactivate an organisation membership (Admin only) |

The earlier `/api/students` path remains as a compatibility alias for `/api/people`, and `student_id` is accepted as a legacy alias in borrowing requests while older clients are phased out.

### Register an organisation

`POST /auth/register`

```json
{
  "institution_name": "Bright Future Academy",
  "institution_type": "school",
  "full_name": "Amina Manager",
  "email": "manager@example.com",
  "password": "a-strong-password-with-12-chars"
}
```

Supported organisation types: `school`, `business`, `healthcare`, `warehouse`, `nonprofit`, and `other`.

### Create a reusable asset

`POST /api/items`

```json
{
  "name": "Laptop",
  "item_type": "asset",
  "quantity": 10
}
```

### Create consumable stock

`POST /api/items`

```json
{
  "name": "Printer paper",
  "item_type": "stock",
  "quantity": 40
}
```

### Assign a reusable asset

`POST /api/borrow-records`

```json
{
  "person_id": "PERSON_UUID",
  "item_id": "ASSET_UUID",
  "quantity": 2
}
```

Reusable assets reduce the available quantity while assigned. A return increases available quantity and cannot exceed the outstanding assignment.

### Issue consumable stock

`POST /api/stock-issues`

```json
{
  "item_id": "STOCK_ITEM_UUID",
  "person_id": "PERSON_UUID",
  "quantity": 5,
  "notes": "Issued for the workshop"
}
```

The recipient is optional. Issued quantity is permanently deducted from the on-hand amount and is not returned through the asset-return workflow.

## Security and current limitations

Passwords are stored as PBKDF2-HMAC-SHA256 hashes. Sessions use random opaque tokens stored as hashes in PostgreSQL, HttpOnly session cookies, and CSRF checks for state-changing requests. Sessions expire after 12 hours. Sign-in and registration attempts share throttling limits of 10 attempts per email/client-IP pair and 60 attempts per client IP in a rolling 15-minute window. Render's public web traffic is identified using the `CF-Connecting-IP` header; local development uses the direct connection address.

The current registration flow creates an account immediately; email verification, password recovery and organisation switching for a single user with multiple memberships are not implemented yet. For a public commercial launch, add email verification, account recovery, organisation invitation/join flows and a support process before opening registration widely.

For PostgreSQL-backed integration tests, set `TEST_DATABASE_URL` to a disposable PostgreSQL database. Tests create and remove isolated schemas. GitHub Actions runs the suite against PostgreSQL 16. Do not use this MVP to store sensitive student, employee or patient information until the product has had a security and privacy review.

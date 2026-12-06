package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)
func TestPasswordHashing(t *testing.T) {
	password := "a-strong-demo-password"

	firstHash, err := hashPassword(password)
	if err != nil {
		t.Fatalf("hashPassword() error = %v", err)
	}
	secondHash, err := hashPassword(password)
	if err != nil {
		t.Fatalf("hashPassword() second call error = %v", err)
	}

	if firstHash == password {
		t.Fatal("password hash must not contain the plain-text password")
	}
	if firstHash == secondHash {
		t.Fatal("separate password hashes should use different random salts")
	}
	if !verifyPassword(password, firstHash) {
		t.Fatal("verifyPassword() rejected the correct password")
	}
	if verifyPassword("a-different-password", firstHash) {
		t.Fatal("verifyPassword() accepted an incorrect password")
	}
	if verifyPassword(password, "invalid-hash") {
		t.Fatal("verifyPassword() accepted a malformed hash")
	}
}

func TestValidatePassword(t *testing.T) {
	if err := validatePassword("short"); err == nil {
		t.Fatal("expected short password to be rejected")
	}
	if err := validatePassword(strings.Repeat("a", maxPasswordLength+1)); err == nil {
		t.Fatal("expected overlong password to be rejected")
	}
	if err := validatePassword("a-valid-long-password"); err != nil {
		t.Fatalf("expected valid password to pass, got %v", err)
	}
}

func TestNormalizeEmail(t *testing.T) {
	got, err := normalizeEmail("  PERSON@Example.COM ")
	if err != nil {
		t.Fatalf("normalizeEmail() error = %v", err)
	}
	if got != "person@example.com" {
		t.Fatalf("normalizeEmail() = %q, want lower-case trimmed email", got)
	}
	if _, err := normalizeEmail("not-an-email"); err == nil {
		t.Fatal("expected malformed email to be rejected")
	}
}

func TestValidCSRFToken(t *testing.T) {
	token, err := generateOpaqueToken()
	if err != nil {
		t.Fatalf("generateOpaqueToken() error = %v", err)
	}
	hash := tokenHash(token)

	if !validCSRFToken(token, token, hash[:]) {
		t.Fatal("valid CSRF token was rejected")
	}
	if validCSRFToken(token, "different-token", hash[:]) {
		t.Fatal("mismatched CSRF header was accepted")
	}
	if validCSRFToken(token, token, make([]byte, 32)) {
		t.Fatal("CSRF token with a different stored hash was accepted")
	}
	if validCSRFToken("invalid", "invalid", hash[:]) {
		t.Fatal("malformed CSRF token was accepted")
	}
}

func TestAdminOnly(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	app := &App{}

	tests := []struct {
		name       string
		role       string
		withUser   bool
		wantStatus int
	}{
		{name: "missing user", wantStatus: http.StatusUnauthorized},
		{name: "staff user", role: "staff", withUser: true, wantStatus: http.StatusForbidden},
		{name: "admin user", role: "admin", withUser: true, wantStatus: http.StatusNoContent},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/api/items", nil)
			if test.withUser {
				session := authSession{User: authUser{ID: "user-id", Role: test.role}}
				request = request.WithContext(
					context.WithValue(request.Context(), authContextKey{}, session),
				)
			}
			response := httptest.NewRecorder()

			app.adminOnly(next).ServeHTTP(response, request)

			if response.Code != test.wantStatus {
				t.Fatalf("status = %d, want %d", response.Code, test.wantStatus)
			}
		})
	}
}

func TestCookieSettings(t *testing.T) {
	response := httptest.NewRecorder()
	setAuthCookies(response, "session-token", "csrf-token", true)

	cookies := response.Result().Cookies()
	if len(cookies) != 2 {
		t.Fatalf("got %d cookies, want 2", len(cookies))
	}
	for _, cookie := range cookies {
		if !cookie.Secure {
			t.Errorf("%s cookie should be Secure", cookie.Name)
		}
		if cookie.SameSite != http.SameSiteLaxMode {
			t.Errorf("%s cookie should use SameSite=Lax", cookie.Name)
		}
		if cookie.Name == sessionCookieName && !cookie.HttpOnly {
			t.Error("session cookie must be HttpOnly")
		}
		if cookie.Name == csrfCookieName && cookie.HttpOnly {
			t.Error("CSRF cookie must be readable by the frontend")
		}
	}
}

func TestSameOriginRequest(t *testing.T) {
	tests := []struct {
		name       string
		origin     string
		fetchSite  string
		wantResult bool
	}{
		{name: "same HTTPS origin", origin: "https://stockra.example.com", wantResult: true},
		{name: "different host", origin: "https://attacker.example", wantResult: false},
		{name: "cross-site fetch metadata", fetchSite: "cross-site", wantResult: false},
		{name: "no origin for non-browser client", wantResult: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "https://stockra.example.com/auth/login", nil)
			request.Header.Set("X-Forwarded-Proto", "https")
			if test.origin != "" {
				request.Header.Set("Origin", test.origin)
			}
			if test.fetchSite != "" {
				request.Header.Set("Sec-Fetch-Site", test.fetchSite)
			}
			if got := sameOriginRequest(request); got != test.wantResult {
				t.Fatalf("sameOriginRequest() = %v, want %v", got, test.wantResult)
			}
		})
	}
}

func TestRoutesRegisterWithoutPatternConflicts(t *testing.T) {
	app := &App{}
	handler := app.routes()
	if handler == nil {
		t.Fatal("routes() returned a nil handler")
	}
}

func TestRequestClientIP(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "https://stockra.example.com/auth/login", nil)
	request.RemoteAddr = "198.51.100.20:4567"
	request.Header.Set("X-Forwarded-For", "203.0.113.15, 198.51.100.20")

	if got := requestClientIP(request, false); got != "198.51.100.20" {
		t.Fatalf("without a trusted proxy, client IP = %q, want socket address", got)
	}
	if got := requestClientIP(request, true); got != "198.51.100.20" {
		t.Fatalf("spoofable X-Forwarded-For must not be trusted, got %q", got)
	}

	request.Header.Set("CF-Connecting-IP", "203.0.113.44")
	if got := requestClientIP(request, true); got != "203.0.113.44" {
		t.Fatalf("with a trusted Render proxy, client IP = %q, want CF-Connecting-IP", got)
	}
	if got := requestClientIP(request, false); got != "198.51.100.20" {
		t.Fatalf("without a trusted proxy, CF-Connecting-IP must be ignored, got %q", got)
	}

	request.Header.Set("CF-Connecting-IP", "not-an-ip")
	if got := requestClientIP(request, true); got != "198.51.100.20" {
		t.Fatalf("invalid CF-Connecting-IP should fall back to socket address, got %q", got)
	}
}

func newAuthRateLimitTestDB(t *testing.T) *pgxpool.Pool {
	t.Helper()

	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not set; skipping PostgreSQL integration test")
	}

	ctx := context.Background()
	adminPool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatalf("connect to test PostgreSQL: %v", err)
	}

	schema := fmt.Sprintf("stockra_auth_test_%d", time.Now().UnixNano())
	if _, err := adminPool.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		adminPool.Close()
		t.Fatalf("create isolated test schema: %v", err)
	}

	config, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		_, _ = adminPool.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
		adminPool.Close()
		t.Fatalf("parse test database URL: %v", err)
	}
	config.ConnConfig.RuntimeParams["search_path"] = schema
	config.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol

	testPool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		_, _ = adminPool.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
		adminPool.Close()
		t.Fatalf("connect to isolated test schema: %v", err)
	}

	migration, err := os.ReadFile("migrations/003_auth.sql")
	if err != nil {
		testPool.Close()
		_, _ = adminPool.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
		adminPool.Close()
		t.Fatalf("read authentication migration: %v", err)
	}
	if _, err := testPool.Exec(ctx, string(migration)); err != nil {
		testPool.Close()
		_, _ = adminPool.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
		adminPool.Close()
		t.Fatalf("apply authentication migration to test schema: %v", err)
	}

	t.Cleanup(func() {
		testPool.Close()
		_, _ = adminPool.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
		adminPool.Close()
	})
	return testPool
}

func TestReserveLoginAttemptLimitsConcurrentRequests(t *testing.T) {
	db := newAuthRateLimitTestDB(t)
	app := &App{DB: db}
	const requests = 100
	const ipLimit = loginIPAttemptLimit

	var wait sync.WaitGroup
	var mutex sync.Mutex
	allowed := 0
	limited := 0
	failures := make([]error, 0)

	for i := 0; i < requests; i++ {
		wait.Add(1)
		go func(index int) {
			defer wait.Done()
			blocked, err := app.reserveLoginAttempt(
				context.Background(),
				fmt.Sprintf("staff-%d@example.test", index),
				"203.0.113.44",
			)
			mutex.Lock()
			defer mutex.Unlock()
			if err != nil {
				failures = append(failures, err)
			} else if blocked {
				limited++
			} else {
				allowed++
			}
		}(i)
	}
	wait.Wait()

	if len(failures) > 0 {
		t.Fatalf("reserveLoginAttempt() errors: %v", failures)
	}
	if allowed != ipLimit || limited != requests-ipLimit {
		t.Fatalf("concurrent reservations: allowed=%d limited=%d; want allowed=%d limited=%d",
			allowed, limited, ipLimit, requests-ipLimit)
	}
}

func TestReserveLoginAttemptLimitsEmailAndIPPair(t *testing.T) {
	db := newAuthRateLimitTestDB(t)
	app := &App{DB: db}

	for attempt := 1; attempt <= loginAttemptLimit+2; attempt++ {
		blocked, err := app.reserveLoginAttempt(
			context.Background(),
			"staff@example.test",
			"198.51.100.77",
		)
		if err != nil {
			t.Fatalf("attempt %d: reserveLoginAttempt() error = %v", attempt, err)
		}
		wantBlocked := attempt > loginAttemptLimit
		if blocked != wantBlocked {
			t.Fatalf("attempt %d: blocked=%v, want %v", attempt, blocked, wantBlocked)
		}
	}
}

func newStockraMigrationTestDB(t *testing.T) *pgxpool.Pool {
	t.Helper()

	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not set; skipping PostgreSQL migration test")
	}

	ctx := context.Background()
	adminPool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatalf("connect to test PostgreSQL: %v", err)
	}

	schema := fmt.Sprintf("stockra_tenant_test_%d", time.Now().UnixNano())
	if _, err := adminPool.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		adminPool.Close()
		t.Fatalf("create isolated test schema: %v", err)
	}

	config, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		_, _ = adminPool.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
		adminPool.Close()
		t.Fatalf("parse test database URL: %v", err)
	}
	config.ConnConfig.RuntimeParams["search_path"] = schema
	config.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol

	testPool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		_, _ = adminPool.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
		adminPool.Close()
		t.Fatalf("connect to isolated test schema: %v", err)
	}

	for _, path := range []string{
		"migrations/001_init.sql",
		"migrations/002_student_names.sql",
		"migrations/003_auth.sql",
	} {
		migration, readErr := os.ReadFile(path)
		if readErr != nil {
			testPool.Close()
			_, _ = adminPool.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
			adminPool.Close()
			t.Fatalf("read migration %s: %v", path, readErr)
		}
		if _, execErr := testPool.Exec(ctx, string(migration)); execErr != nil {
			testPool.Close()
			_, _ = adminPool.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
			adminPool.Close()
			t.Fatalf("apply migration %s: %v", path, execErr)
		}
	}

	t.Cleanup(func() {
		testPool.Close()
		_, _ = adminPool.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
		adminPool.Close()
	})
	return testPool
}

func TestMultiTenantMigrationPreservesExistingSchoolData(t *testing.T) {
	db := newStockraMigrationTestDB(t)
	ctx := context.Background()

	var userID, itemID, personID string
	if err := db.QueryRow(ctx, `
		INSERT INTO users (full_name, email, password_hash, role)
		VALUES ('Legacy Admin', 'legacy-admin@example.test', 'test-hash', 'admin')
		RETURNING id::text
	`).Scan(&userID); err != nil {
		t.Fatalf("seed existing administrator: %v", err)
	}
	if err := db.QueryRow(ctx, `
		INSERT INTO items (name, total_quantity, available_quantity)
		VALUES ('Legacy Laptop', 12, 9)
		RETURNING id::text
	`).Scan(&itemID); err != nil {
		t.Fatalf("seed existing item: %v", err)
	}
	if err := db.QueryRow(ctx, `
		INSERT INTO students (name)
		VALUES ('Legacy Student')
		RETURNING id::text
	`).Scan(&personID); err != nil {
		t.Fatalf("seed existing student: %v", err)
	}
	if _, err := db.Exec(ctx, `
		INSERT INTO borrow_records (student_id, item_id, quantity)
		VALUES ($1::uuid, $2::uuid, 3)
	`, personID, itemID); err != nil {
		t.Fatalf("seed existing borrowing record: %v", err)
	}

	migration, err := os.ReadFile("migrations/004_multi_tenant_inventory.sql")
	if err != nil {
		t.Fatalf("read multi-tenant migration: %v", err)
	}
	if _, err := db.Exec(ctx, string(migration)); err != nil {
		t.Fatalf("apply multi-tenant migration: %v", err)
	}
	// The migration is designed to be safe to retry.
	if _, err := db.Exec(ctx, string(migration)); err != nil {
		t.Fatalf("reapply multi-tenant migration: %v", err)
	}

	var institutionID, itemType string
	var total, available int
	if err := db.QueryRow(ctx, `
		SELECT institution_id::text, item_type, total_quantity, available_quantity
		FROM items WHERE id = $1::uuid
	`, itemID).Scan(&institutionID, &itemType, &total, &available); err != nil {
		t.Fatalf("read migrated item: %v", err)
	}
	if itemType != "asset" || total != 12 || available != 9 {
		t.Fatalf("legacy item changed unexpectedly: type=%q total=%d available=%d", itemType, total, available)
	}

	var legacyInstitution string
	if err := db.QueryRow(ctx, `
		SELECT id::text FROM institutions WHERE slug = 'legacy-stockra-workspace'
	`).Scan(&legacyInstitution); err != nil {
		t.Fatalf("read legacy workspace: %v", err)
	}
	if institutionID != legacyInstitution {
		t.Fatalf("legacy item institution = %s, want %s", institutionID, legacyInstitution)
	}

	var migratedPersonID, personName string
	if err := db.QueryRow(ctx, `
		SELECT id::text, name FROM people WHERE id = $1::uuid
	`, personID).Scan(&migratedPersonID, &personName); err != nil {
		t.Fatalf("read migrated person: %v", err)
	}
	if migratedPersonID != personID || personName != "Legacy Student" {
		t.Fatalf("legacy person was not preserved: id=%s name=%q", migratedPersonID, personName)
	}

	var recordPersonID, recordInstitutionID string
	if err := db.QueryRow(ctx, `
		SELECT person_id::text, institution_id::text
		FROM borrow_records WHERE item_id = $1::uuid
	`, itemID).Scan(&recordPersonID, &recordInstitutionID); err != nil {
		t.Fatalf("read migrated borrowing record: %v", err)
	}
	if recordPersonID != personID || recordInstitutionID != legacyInstitution {
		t.Fatalf("legacy borrowing relationship was not preserved: person=%s institution=%s", recordPersonID, recordInstitutionID)
	}

	var membershipRole string
	if err := db.QueryRow(ctx, `
		SELECT role FROM institution_memberships
		WHERE institution_id = $1::uuid AND user_id = $2::uuid
	`, legacyInstitution, userID).Scan(&membershipRole); err != nil {
		t.Fatalf("read legacy admin membership: %v", err)
	}
	if membershipRole != "admin" {
		t.Fatalf("legacy administrator role = %q, want admin", membershipRole)
	}

	// The old students route can continue writing through the compatibility view.
	var compatPersonID string
	if err := db.QueryRow(ctx, `
		INSERT INTO students (name) VALUES ('Legacy Compatibility Person')
		RETURNING id::text
	`).Scan(&compatPersonID); err != nil {
		t.Fatalf("insert through legacy students view: %v", err)
	}
	var compatPersonInstitution string
	if err := db.QueryRow(ctx, `
		SELECT institution_id::text FROM people WHERE id = $1::uuid
	`, compatPersonID).Scan(&compatPersonInstitution); err != nil {
		t.Fatalf("read compatibility person tenant: %v", err)
	}
	if compatPersonInstitution != legacyInstitution {
		t.Fatalf("legacy students view wrote to institution %s, want %s", compatPersonInstitution, legacyInstitution)
	}

	// The old app can create an item without passing the new institution_id.
	var compatItemID, compatItemInstitution string
	if err := db.QueryRow(ctx, `
		INSERT INTO items (name, total_quantity, available_quantity)
		VALUES ('Legacy App Insert', 2, 2)
		RETURNING id::text, institution_id::text
	`).Scan(&compatItemID, &compatItemInstitution); err != nil {
		t.Fatalf("insert item using old schema: %v", err)
	}
	if compatItemInstitution != legacyInstitution {
		t.Fatalf("legacy item insert wrote to institution %s, want %s", compatItemInstitution, legacyInstitution)
	}

	// Both old student_id writes and new person_id reads must remain connected.
	var compatRecordPersonID, compatRecordInstitution string
	if err := db.QueryRow(ctx, `
		INSERT INTO borrow_records (student_id, item_id, quantity)
		VALUES ($1::uuid, $2::uuid, 1)
		RETURNING person_id::text, institution_id::text
	`, compatPersonID, compatItemID).Scan(&compatRecordPersonID, &compatRecordInstitution); err != nil {
		t.Fatalf("insert borrowing using old schema: %v", err)
	}
	if compatRecordPersonID != compatPersonID || compatRecordInstitution != legacyInstitution {
		t.Fatalf("legacy borrow insert did not sync tenant/person: person=%s institution=%s", compatRecordPersonID, compatRecordInstitution)
	}

	// The existing version's session insert omits institution_id; the migration
	// assigns those sessions to the preserved workspace until the new app deploys.
	var compatSessionInstitution string
	if err := db.QueryRow(ctx, `
		INSERT INTO user_sessions (user_id, token_hash, csrf_token_hash, expires_at)
		VALUES (
			$1::uuid,
			decode(repeat('02', 32), 'hex'),
			decode(repeat('03', 32), 'hex'),
			NOW() + INTERVAL '1 hour'
		)
		RETURNING institution_id::text
	`, userID).Scan(&compatSessionInstitution); err != nil {
		t.Fatalf("insert session using old schema: %v", err)
	}
	if compatSessionInstitution != legacyInstitution {
		t.Fatalf("legacy session assigned to institution %s, want %s", compatSessionInstitution, legacyInstitution)
	}

	// The old application creates users without setting a tenant context.
	// The migration trigger should attach those accounts to the legacy workspace.
	var legacyStaffID string
	if err := db.QueryRow(ctx, `
		INSERT INTO users (full_name, email, password_hash, role)
		VALUES ('Legacy Staff', 'legacy-staff@example.test', 'test-hash', 'staff')
		RETURNING id::text
	`).Scan(&legacyStaffID); err != nil {
		t.Fatalf("insert user through old application path: %v", err)
	}
	var legacyStaffInstitution string
	if err := db.QueryRow(ctx, `
		SELECT institution_id::text FROM institution_memberships
		WHERE user_id = $1::uuid AND role = 'staff'
	`, legacyStaffID).Scan(&legacyStaffInstitution); err != nil {
		t.Fatalf("read compatibility staff membership: %v", err)
	}
	if legacyStaffInstitution != legacyInstitution {
		t.Fatalf("legacy staff assigned to institution %s, want %s", legacyStaffInstitution, legacyInstitution)
	}
}

func TestOrganisationRegistrationAndTenantIsolation(t *testing.T) {
	db := newStockraMigrationTestDB(t)
	migration, err = os.ReadFile("migrations/004_multi_tenant_inventory.sql")
	if err != nil {
		t.Fatalf("read multi-tenant migration: %v", err)
	}
	if _, err := db.Exec(context.Background(), string(migration)); err != nil {
		t.Fatalf("apply multi-tenant migration before registration: %v", err)
	}
	app := &App{DB: db}

	register := func(name, email string) authUser {
		t.Helper()
		payload := registerInstitutionRequest{
			InstitutionName: name,
			InstitutionType: "business",
			FullName:        name + " Manager",
			Email:           email,
			Password:        "a-strong-registration-password",
		}
		body, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal registration request: %v", err)
		}
		request := httptest.NewRequest(http.MethodPost, "/auth/register", strings.NewReader(string(body)))
		request.RemoteAddr = "198.51.100.90:4567"
		response := httptest.NewRecorder()
		app.registerHandler(response, request)

		if response.Code != http.StatusCreated {
			t.Fatalf("register %s: status=%d body=%s", name, response.Code, response.Body.String())
		}
		var user authUser
		if err := json.Unmarshal(response.Body.Bytes(), &user); err != nil {
			t.Fatalf("decode registration response: %v", err)
		}
		if user.Role != "admin" || user.InstitutionID == "" {
			t.Fatalf("registration did not create an organisation admin: %+v", user)
		}
		cookies := response.Result().Cookies()
		if len(cookies) != 2 {
			t.Fatalf("registration created %d auth cookies, want 2", len(cookies))
		}
		return user
	}

	first := register("Northside Office", "manager-one@example.test")
	second := register("Greenfield Clinic", "manager-two@example.test")

	// Rerunning the migration after tenant registration must not attach either
	// new organisation's Admin to the legacy Stockra workspace.
	migration, err := os.ReadFile("migrations/004_multi_tenant_inventory.sql")
	if err != nil {
		t.Fatalf("read repeat multi-tenant migration: %v", err)
	}
	if _, err := db.Exec(context.Background(), string(migration)); err != nil {
		t.Fatalf("reapply multi-tenant migration after tenant registration: %v", err)
	}

	if first.InstitutionID == second.InstitutionID {
		t.Fatal("separate organisation registrations received the same institution ID")
	}

	// An Admin can create another Admin inside their own workspace.
	newAdminPayload, err := json.Marshal(createStaffRequest{
		FullName: "Second Northside Admin",
		Email:    "manager-three@example.test",
		Password: "another-strong-password-123",
		Role:     "admin",
	})
	if err != nil {
		t.Fatalf("marshal new admin request: %v", err)
	}
	adminRequest := httptest.NewRequest(http.MethodPost, "/api/users", strings.NewReader(string(newAdminPayload)))
	adminRequest = adminRequest.WithContext(context.WithValue(adminRequest.Context(), authContextKey{}, authSession{User: first}))
	adminResponse := httptest.NewRecorder()
	app.usersHandler(adminResponse, adminRequest)
	if adminResponse.Code != http.StatusCreated {
		t.Fatalf("first Admin could not create another Admin: status=%d body=%s", adminResponse.Code, adminResponse.Body.String())
	}
	var createdAdmin staffAccount
	if err := json.Unmarshal(adminResponse.Body.Bytes(), &createdAdmin); err != nil {
		t.Fatalf("decode created Admin: %v", err)
	}
	if createdAdmin.Role != "admin" {
		t.Fatalf("created account role=%q, want admin", createdAdmin.Role)
	}
	var createdAdminMemberships int
	if err := db.QueryRow(context.Background(), `
		SELECT COUNT(*) FROM institution_memberships
		WHERE user_id = $1::uuid AND institution_id = $2::uuid AND role = 'admin'
	`, createdAdmin.ID, first.InstitutionID).Scan(&createdAdminMemberships); err != nil {
		t.Fatalf("read created Admin membership: %v", err)
	}
	if createdAdminMemberships != 1 {
		t.Fatalf("created Admin belongs to %d memberships in the creating organisation, want 1", createdAdminMemberships)
	}
	var legacyMemberships int
	if err := db.QueryRow(context.Background(), `
		SELECT COUNT(*) FROM institution_memberships
		WHERE user_id = $1::uuid
		  AND institution_id = (SELECT id FROM institutions WHERE slug = 'legacy-stockra-workspace')
	`, createdAdmin.ID).Scan(&legacyMemberships); err != nil {
		t.Fatalf("check created Admin legacy membership: %v", err)
	}
	if legacyMemberships != 0 {
		t.Fatalf("new organisation Admin received %d unintended legacy memberships", legacyMemberships)
	}

	// A Staff member must be rejected by the Admin-only account management route.
	staffRequest := httptest.NewRequest(http.MethodPost, "/api/users", strings.NewReader(string(newAdminPayload)))
	staffSession := authSession{User: authUser{ID: second.ID, Role: "staff", InstitutionID: second.InstitutionID}}
	staffRequest = staffRequest.WithContext(context.WithValue(staffRequest.Context(), authContextKey{}, staffSession))
	staffResponse := httptest.NewRecorder()
	app.adminOnly(http.HandlerFunc(app.usersHandler)).ServeHTTP(staffResponse, staffRequest)
	if staffResponse.Code != http.StatusForbidden {
		t.Fatalf("Staff account creation status=%d, want forbidden", staffResponse.Code)
	}

	for _, user := range []authUser{first, second} {
		var membershipCount int
		if err := db.QueryRow(context.Background(), `
			SELECT COUNT(*) FROM institution_memberships
			WHERE institution_id = $1::uuid AND user_id = $2::uuid AND role = 'admin'
		`, user.InstitutionID, user.ID).Scan(&membershipCount); err != nil {
			t.Fatalf("read organisation membership: %v", err)
		}
		if membershipCount != 1 {
			t.Fatalf("organisation admin membership count=%d, want 1", membershipCount)
		}
		var totalMemberships int
		if err := db.QueryRow(context.Background(), `
			SELECT COUNT(*) FROM institution_memberships WHERE user_id = $1::uuid
		`, user.ID).Scan(&totalMemberships); err != nil {
			t.Fatalf("count all admin memberships: %v", err)
		}
		if totalMemberships != 1 {
			t.Fatalf("registration created %d memberships for one organisation, want exactly 1", totalMemberships)
		}
	}

	for _, user := range []authUser{first, second} {
		if _, err := db.Exec(context.Background(), `
			INSERT INTO items (institution_id, name, item_type, total_quantity, available_quantity)
			VALUES ($1::uuid, $2, 'asset', 4, 4)
		`, user.InstitutionID, user.InstitutionName+" Laptop"); err != nil {
			t.Fatalf("seed item for %s: %v", user.InstitutionName, err)
		}
	}

	request := httptest.NewRequest(http.MethodGet, "/api/items", nil)
	session := authSession{User: first}
	request = request.WithContext(context.WithValue(request.Context(), authContextKey{}, session))
	response := httptest.NewRecorder()
	app.listItems(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("list first organisation items: status=%d body=%s", response.Code, response.Body.String())
	}
	var items []Item
	if err := json.Unmarshal(response.Body.Bytes(), &items); err != nil {
		t.Fatalf("decode first organisation items: %v", err)
	}
	if len(items) != 1 || items[0].Name != "Northside Office Laptop" {
		t.Fatalf("first organisation saw unexpected inventory: %+v", items)
	}
}


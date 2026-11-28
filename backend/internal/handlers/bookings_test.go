package handlers

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"kleiora-backend/internal/config"
	"kleiora-backend/internal/models"
	"kleiora-backend/internal/services"

	"github.com/glebarez/sqlite"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

func bookingTestApp(t *testing.T) (*fiber.App, *gorm.DB) {
	t.Helper()
	t.Setenv("TELEGRAM_BOT_TOKEN", "")
	t.Setenv("TELEGRAM_CHAT_ID", "")
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.User{}, &models.Package{}, &models.PromoSetting{}, &models.BookingSequence{}, &models.Booking{}, &models.PaymentNotice{}, &models.Gallery{}, &models.Photo{}, &models.Selection{}); err != nil {
		t.Fatal(err)
	}
	pkg := models.Package{Code: "premium", Name: "Premium", Price: 1250000, DurationHours: 3, LocationCount: 3, EditedPhotos: 60, IsActive: true}
	if err := db.Create(&pkg).Error; err != nil {
		t.Fatal(err)
	}
	uploadDir := t.TempDir()
	h := NewHandler(db, &config.Config{JWTSecret: "test-secret", UploadDir: uploadDir, PaymentProofDir: uploadDir + "/.private/payment-proofs", Environment: "development"}, services.NewDriveService(""))
	app := fiber.New()
	app.Get("/availability", h.GetAvailability)
	app.Post("/bookings", h.CreateBooking)
	app.Get("/bookings/:code", h.GetBooking)
	app.Post("/bookings/:code/payment-proof", h.UploadPaymentProof)
	app.Get("/studio/bookings", h.ListBookings)
	app.Post("/studio/bookings/:code/access-token", h.RotateBookingAccessToken)
	app.Get("/studio/bookings/:code/payment-proof", h.ViewPaymentProof)
	app.Patch("/studio/bookings/:code/verify-payment", h.VerifyBookingPayment)
	app.Delete("/studio/bookings/:code", h.DeleteBooking)
	app.Post("/galleries/:slug/select", h.SubmitSelection)
	return app, db
}

func postBooking(t *testing.T, app *fiber.App, name string) *http.Response {
	return postBookingAt(t, app, name, "2099-08-20", "10")
}

func postBookingAt(t *testing.T, app *fiber.App, name, sessionDate, sessionHour string) *http.Response {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"package_code": "premium", "full_name": name, "campus_name": "Universitas Hasanuddin", "whatsapp": "081234567890", "session_date": sessionDate, "session_hour": sessionHour, "session_location": "Makassar", "payment_type": "dp"})
	req := httptest.NewRequest("POST", "/bookings", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	response, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	return response
}

func decodeCreatedBooking(t *testing.T, response *http.Response) models.Booking {
	t.Helper()
	if response.StatusCode != fiber.StatusCreated {
		t.Fatalf("expected booking creation to return 201, got %d", response.StatusCode)
	}
	var payload struct {
		Booking models.Booking `json:"booking"`
	}
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	return payload.Booking
}

func TestCreateBookingCalculatesDPAndEnforcesCapacity(t *testing.T) {
	app, _ := bookingTestApp(t)
	response := postBooking(t, app, "Alya")
	if response.StatusCode != fiber.StatusCreated {
		t.Fatalf("expected booking for Alya to succeed, got %d", response.StatusCode)
	}
	var payload struct {
		Booking models.Booking `json:"booking"`
	}
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if payload.Booking.AmountDue != 625000 {
		t.Fatalf("expected DP 625000, got %d", payload.Booking.AmountDue)
	}
	if response := postBooking(t, app, "Bima"); response.StatusCode != fiber.StatusConflict {
		t.Fatalf("expected full slot to return 409, got %d", response.StatusCode)
	}
}

func TestBookingSequenceResetsEachYearWithoutDeletingBookings(t *testing.T) {
	app, db := bookingTestApp(t)
	first := decodeCreatedBooking(t, postBookingAt(t, app, "Year One A", "2099-08-20", "10"))
	second := decodeCreatedBooking(t, postBookingAt(t, app, "Year One B", "2099-08-21", "10"))
	newYear := decodeCreatedBooking(t, postBookingAt(t, app, "Year Two A", "2100-01-02", "10"))

	if !strings.HasSuffix(first.Code, "-001") || !strings.HasSuffix(second.Code, "-002") {
		t.Fatalf("expected 2099 sequence 001/002, got %s and %s", first.Code, second.Code)
	}
	if !strings.HasSuffix(newYear.Code, "-001") {
		t.Fatalf("expected 2100 sequence to reset to 001, got %s", newYear.Code)
	}
	var bookingCount int64
	if err := db.Model(&models.Booking{}).Count(&bookingCount).Error; err != nil {
		t.Fatal(err)
	}
	if bookingCount != 3 {
		t.Fatalf("expected all historical bookings to remain, got %d", bookingCount)
	}
}

func TestBookingSequenceContinuesFromExistingAnnualCodes(t *testing.T) {
	app, db := bookingTestApp(t)
	var pkg models.Package
	if err := db.Where("code = ?", "premium").First(&pkg).Error; err != nil {
		t.Fatal(err)
	}
	existing := models.Booking{
		Code: "KLR-PKG-010199-007", PackageID: pkg.ID, FullName: "Existing", CampusName: "Campus", WhatsApp: "081234567890",
		SessionDate: "2099-01-01", SessionHour: "10", SessionLocation: "Makassar", PaymentType: "full", AmountDue: pkg.Price,
		PaymentStatus: "pending", Status: "pending_payment",
	}
	if err := db.Create(&existing).Error; err != nil {
		t.Fatal(err)
	}
	created := decodeCreatedBooking(t, postBookingAt(t, app, "Next Existing", "2099-08-22", "10"))
	if !strings.HasSuffix(created.Code, "-008") {
		t.Fatalf("expected existing annual sequence to continue at 008, got %s", created.Code)
	}
}

func createBookingForTest(t *testing.T, app *fiber.App, name string) (models.Booking, string) {
	t.Helper()
	response := postBooking(t, app, name)
	if response.StatusCode != fiber.StatusCreated {
		t.Fatalf("expected booking creation to return 201, got %d", response.StatusCode)
	}
	var payload struct {
		Booking     models.Booking `json:"booking"`
		AccessToken string         `json:"access_token"`
	}
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if payload.AccessToken == "" {
		t.Fatal("expected a booking access token")
	}
	return payload.Booking, payload.AccessToken
}

func TestBookingDetailsAndPaymentProofRequireAccessToken(t *testing.T) {
	app, db := bookingTestApp(t)
	booking, accessToken := createBookingForTest(t, app, "Dewi")
	// Historical manual bookings remain verifiable; new QRIS bookings cannot upload proofs.
	if err := db.Model(&booking).Updates(map[string]any{"payment_order_id": nil, "payment_method": "transfer"}).Error; err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(http.MethodGet, "/bookings/"+booking.Code, nil)
	response, err := app.Test(request)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != fiber.StatusUnauthorized {
		t.Fatalf("expected booking details without token to return 401, got %d", response.StatusCode)
	}

	request = httptest.NewRequest(http.MethodGet, "/bookings/"+booking.Code, nil)
	request.Header.Set(bookingTokenHeader, accessToken)
	response, err = app.Test(request)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != fiber.StatusOK {
		t.Fatalf("expected booking details with token to return 200, got %d", response.StatusCode)
	}

	request = httptest.NewRequest(http.MethodPost, "/bookings/"+booking.Code+"/payment-proof", nil)
	response, err = app.Test(request)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != fiber.StatusUnauthorized {
		t.Fatalf("expected payment upload without token to return 401, got %d", response.StatusCode)
	}

	proofBytes, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}
	var upload bytes.Buffer
	writer := multipart.NewWriter(&upload)
	part, err := writer.CreateFormFile("proof", "proof.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(proofBytes); err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteField("payment_method", "transfer"); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request = httptest.NewRequest(http.MethodPost, "/bookings/"+booking.Code+"/payment-proof", &upload)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	request.Header.Set(bookingTokenHeader, accessToken)
	response, err = app.Test(request)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != fiber.StatusOK {
		t.Fatalf("expected payment upload with token to return 200, got %d", response.StatusCode)
	}

	var stored models.Booking
	if err := db.First(&stored, booking.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.AccessTokenHash == "" || stored.AccessTokenHash == accessToken {
		t.Fatal("expected only a non-plaintext access-token hash to be persisted")
	}
	if !strings.Contains(filepath.ToSlash(stored.PaymentProofPath), "/.private/payment-proofs/") {
		t.Fatalf("expected payment proof in private storage, got %s", stored.PaymentProofPath)
	}
	if _, err := os.Stat(stored.PaymentProofPath); err != nil {
		t.Fatalf("expected stored payment proof to exist: %v", err)
	}
	request = httptest.NewRequest(http.MethodGet, "/studio/bookings/"+booking.Code+"/payment-proof", nil)
	response, err = app.Test(request)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != fiber.StatusOK {
		t.Fatalf("expected admin proof view to return 200, got %d", response.StatusCode)
	}
	proofVersion := response.Header.Get(paymentProofVersionHeader)
	// Drain and close the body so the underlying file handle is released before
	// t.Cleanup removes TempDir (required on Windows which locks open files).
	_, _ = io.Copy(io.Discard, response.Body)
	_ = response.Body.Close()
	if proofVersion == "" {
		t.Fatal("expected proof view to return its version")
	}
	request = httptest.NewRequest(http.MethodPatch, "/studio/bookings/"+booking.Code+"/verify-payment", nil)
	request.Header.Set(paymentProofVersionHeader, "wrong-version")
	response, err = app.Test(request)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != fiber.StatusConflict {
		t.Fatalf("expected wrong proof version verification to return 409, got %d", response.StatusCode)
	}
	request = httptest.NewRequest(http.MethodPatch, "/studio/bookings/"+booking.Code+"/verify-payment", nil)
	request.Header.Set(paymentProofVersionHeader, proofVersion)
	response, err = app.Test(request)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != fiber.StatusOK {
		t.Fatalf("expected current proof version verification to return 200, got %d", response.StatusCode)
	}
	request = httptest.NewRequest(http.MethodPost, "/bookings/"+booking.Code+"/payment-proof", nil)
	request.Header.Set(bookingTokenHeader, accessToken)
	response, err = app.Test(request)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != fiber.StatusConflict {
		t.Fatalf("expected finalized payment proof replacement to return 409, got %d", response.StatusCode)
	}
}

func TestAdminCanRotateAccessTokenForLegacyBooking(t *testing.T) {
	app, db := bookingTestApp(t)
	booking, oldToken := createBookingForTest(t, app, "Legacy Client")
	if err := db.Model(&models.Booking{}).Where("id = ?", booking.ID).Update("access_token_hash", "").Error; err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(http.MethodPost, "/studio/bookings/"+booking.Code+"/access-token", nil)
	response, err := app.Test(request)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != fiber.StatusOK {
		t.Fatalf("expected token recovery to return 200, got %d", response.StatusCode)
	}
	var payload struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if payload.AccessToken == "" || payload.AccessToken == oldToken {
		t.Fatal("expected a fresh access token")
	}

	request = httptest.NewRequest(http.MethodGet, "/bookings/"+booking.Code, nil)
	request.Header.Set(bookingTokenHeader, payload.AccessToken)
	response, err = app.Test(request)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != fiber.StatusOK {
		t.Fatalf("expected recovered access token to authorize booking, got %d", response.StatusCode)
	}
}

func TestRotateAccessTokenRouteRequiresAdminAuthentication(t *testing.T) {
	_, db := bookingTestApp(t)
	h := NewHandler(db, &config.Config{JWTSecret: "test-secret", Environment: "production"}, services.NewDriveService(""))
	app := fiber.New()
	studio := app.Group("/studio", h.AdminRequired)
	studio.Post("/bookings/:code/access-token", h.RotateBookingAccessToken)

	response, err := app.Test(httptest.NewRequest(http.MethodPost, "/studio/bookings/ANY/access-token", nil))
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != fiber.StatusUnauthorized {
		t.Fatalf("expected unauthenticated token rotation to return 401, got %d", response.StatusCode)
	}
}

func TestSubmitSelectionDoesNotVerifyOrCompleteBooking(t *testing.T) {
	app, db := bookingTestApp(t)
	booking, _ := createBookingForTest(t, app, "Eka")
	gallery := models.Gallery{
		Slug: "secure-gallery", PhotographerID: 1, BookingID: &booking.ID,
		DriveFolderID: "folder", Title: "Eka Gallery", ClientName: "Eka", MaxSelection: 3, Status: "active",
		Photos: []models.Photo{
			{DriveFileID: "drive-10", FileName: "photo-10.jpg"},
			{DriveFileID: "drive-2", FileName: "photo-2.jpg"},
			{DriveFileID: "drive-1", FileName: "photo-1.jpg"},
		},
	}
	if err := db.Create(&gallery).Error; err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{"selected_files": []string{"drive-10", "drive-1", "drive-2"}})
	request := httptest.NewRequest(http.MethodPost, "/galleries/secure-gallery/select", bytes.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	response, err := app.Test(request)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != fiber.StatusOK {
		t.Fatalf("expected selection submission to return 200, got %d", response.StatusCode)
	}
	if err := db.First(&booking, booking.ID).Error; err != nil {
		t.Fatal(err)
	}
	if booking.PaymentStatus != "pending" || booking.Status != "pending_payment" {
		t.Fatalf("selection changed booking state to %s/%s", booking.PaymentStatus, booking.Status)
	}
	var selection models.Selection
	if err := db.Where("gallery_id = ?", gallery.ID).First(&selection).Error; err != nil {
		t.Fatal(err)
	}
	if selection.SelectedFiles != `["photo-1.jpg","photo-2.jpg","photo-10.jpg"]` {
		t.Fatalf("expected naturally sorted selected files, got %s", selection.SelectedFiles)
	}
}

func TestListBookingsIsReadOnlyAndDoesNotFuzzyLinkGallery(t *testing.T) {
	app, db := bookingTestApp(t)
	booking, _ := createBookingForTest(t, app, "Fajar")
	gallery := models.Gallery{Slug: "unlinked-gallery", PhotographerID: 1, DriveFolderID: "folder", Title: "Fajar graduation", ClientName: "Fajar", Status: "submitted"}
	if err := db.Create(&gallery).Error; err != nil {
		t.Fatal(err)
	}

	response, err := app.Test(httptest.NewRequest(http.MethodGet, "/studio/bookings", nil))
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != fiber.StatusOK {
		t.Fatalf("expected list bookings to return 200, got %d", response.StatusCode)
	}
	if err := db.First(&booking, booking.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.First(&gallery, gallery.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gallery.BookingID != nil || booking.PaymentStatus != "pending" || booking.Status != "pending_payment" {
		t.Fatal("listing bookings mutated a booking or fuzzy-linked an unrelated gallery")
	}
}

func TestListBookingsSupportsServerSidePaginationSearchFilterAndSort(t *testing.T) {
	app, db := bookingTestApp(t)
	var pkg models.Package
	if err := db.Where("code = ?", "premium").First(&pkg).Error; err != nil {
		t.Fatal(err)
	}
	for index := 1; index <= 13; index++ {
		booking := models.Booking{
			Code: fmt.Sprintf("KLR-TEST-%03d", index), PackageID: pkg.ID,
			FullName: fmt.Sprintf("Client %02d", index), CampusName: "Campus", WhatsApp: fmt.Sprintf("08120000%04d", index),
			SessionDate: "2099-09-01", SessionHour: "10", SessionLocation: "Makassar",
			PaymentType: "dp", AmountDue: int64(index * 1000), PaymentStatus: "pending", Status: "pending_payment",
		}
		if index%3 == 0 {
			booking.PaymentStatus = "submitted"
		}
		if index%4 == 0 {
			booking.PaymentStatus = "verified"
			booking.Status = "completed"
		}
		if err := db.Create(&booking).Error; err != nil {
			t.Fatal(err)
		}
	}

	response, err := app.Test(httptest.NewRequest(http.MethodGet, "/studio/bookings?page=2&per_page=5&search=client&sort_by=code&sort_dir=asc", nil))
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Bookings []models.Booking `json:"bookings"`
		Meta     struct {
			Page       int `json:"page"`
			PerPage    int `json:"per_page"`
			Total      int `json:"total"`
			TotalPages int `json:"total_pages"`
		} `json:"meta"`
		Summary struct {
			Total       int `json:"total"`
			NeedsAction int `json:"needs_action"`
			Confirmed   int `json:"confirmed"`
			Completed   int `json:"completed"`
		} `json:"summary"`
	}
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != fiber.StatusOK || len(payload.Bookings) != 5 {
		t.Fatalf("expected second page with 5 rows, got status %d and %d rows", response.StatusCode, len(payload.Bookings))
	}
	// Default "all" filter hides completed bookings (index 4, 8, 12 → KLR-TEST-004, KLR-TEST-008, KLR-TEST-012).
	// 13 total − 3 completed = 10 visible; sorted by code ASC:
	// page 1: 001,002,003,005,006 | page 2: 007,009,010,011,013
	if payload.Bookings[0].Code != "KLR-TEST-007" || payload.Bookings[4].Code != "KLR-TEST-013" {
		t.Fatalf("unexpected sorted page: %s ... %s", payload.Bookings[0].Code, payload.Bookings[4].Code)
	}
	if payload.Meta.Page != 2 || payload.Meta.PerPage != 5 || payload.Meta.Total != 10 || payload.Meta.TotalPages != 2 {
		t.Fatalf("unexpected pagination metadata: %+v", payload.Meta)
	}
	// Summary counts are always over all bookings regardless of the active filter.
	if payload.Summary.Total != 13 || payload.Summary.NeedsAction != 3 || payload.Summary.Completed != 3 {
		t.Fatalf("unexpected booking summary: %+v", payload.Summary)
	}

	filtered, err := app.Test(httptest.NewRequest(http.MethodGet, "/studio/bookings?filter=needs_action&per_page=10", nil))
	if err != nil {
		t.Fatal(err)
	}
	var filteredPayload struct {
		Bookings []models.Booking `json:"bookings"`
		Meta     struct {
			Total int `json:"total"`
		} `json:"meta"`
	}
	if err := json.NewDecoder(filtered.Body).Decode(&filteredPayload); err != nil {
		t.Fatal(err)
	}
	if filteredPayload.Meta.Total != 3 || len(filteredPayload.Bookings) != 3 {
		t.Fatalf("expected 3 bookings needing action, got total %d and %d rows", filteredPayload.Meta.Total, len(filteredPayload.Bookings))
	}
}

func TestDeleteBookingOnlyDeletesExactlyLinkedGallery(t *testing.T) {
	app, db := bookingTestApp(t)
	booking, _ := createBookingForTest(t, app, "Gita")
	if err := db.Model(&booking).Update("payment_order_id", nil).Error; err != nil {
		t.Fatal(err)
	}
	linked := models.Gallery{Slug: "linked-gallery", PhotographerID: 1, BookingID: &booking.ID, DriveFolderID: "folder-1", Title: "Gita", ClientName: "Gita", Status: "active"}
	unrelated := models.Gallery{Slug: "unrelated-gallery", PhotographerID: 1, DriveFolderID: "folder-2", Title: "Gita graduation", ClientName: "Gita", Status: "active"}
	if err := db.Create(&linked).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&unrelated).Error; err != nil {
		t.Fatal(err)
	}

	response, err := app.Test(httptest.NewRequest(http.MethodDelete, "/studio/bookings/"+booking.Code, nil))
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != fiber.StatusOK {
		t.Fatalf("expected delete booking to return 200, got %d", response.StatusCode)
	}
	if err := db.First(&unrelated, unrelated.ID).Error; err != nil {
		t.Fatalf("expected similarly named unlinked gallery to remain: %v", err)
	}
	if err := db.First(&linked, linked.ID).Error; !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("expected exactly linked gallery to be deleted, got %v", err)
	}
}

func TestDeleteExpiredBookingWithPaymentOrderID(t *testing.T) {
	app, db := bookingTestApp(t)
	booking, _ := createBookingForTest(t, app, "ExpiredUser")
	orderID := "ORDER-EXPIRED-123"
	if err := db.Model(&booking).Updates(map[string]any{"payment_order_id": orderID, "status": "expired", "payment_status": "expired"}).Error; err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodDelete, "/studio/bookings/"+booking.Code, nil)
	response, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != fiber.StatusOK {
		t.Fatalf("expected expired booking to be deleted with status 200, got %d", response.StatusCode)
	}
	var count int64
	db.Model(&models.Booking{}).Where("code = ?", booking.Code).Count(&count)
	if count != 0 {
		t.Fatalf("expected expired booking record to be deleted, count: %d", count)
	}
}

func TestConcurrentBookingRequestsCannotExceedSlotCapacity(t *testing.T) {
	app, db := bookingTestApp(t)
	const requests = 8
	statuses := make(chan int, requests)
	var wg sync.WaitGroup
	for i := 0; i < requests; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			response := postBooking(t, app, "Concurrent "+string(rune('A'+index)))
			statuses <- response.StatusCode
		}(i)
	}
	wg.Wait()
	close(statuses)
	created := 0
	for status := range statuses {
		if status == fiber.StatusCreated {
			created++
		} else if status != fiber.StatusConflict {
			t.Fatalf("expected 201 or 409, got %d", status)
		}
	}
	if created != int(slotCapacity) {
		t.Fatalf("expected exactly %d bookings, got %d", slotCapacity, created)
	}
	var count int64
	if err := db.Model(&models.Booking{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != slotCapacity {
		t.Fatalf("expected %d persisted bookings, got %d", slotCapacity, count)
	}
}

func TestRegistrationCreatesAdminOnlyOutsideProduction(t *testing.T) {
	app, db := bookingTestApp(t)
	h := NewHandler(db, &config.Config{Environment: "development"}, services.NewDriveService(""))
	app.Post("/register", h.Register)
	body := []byte(`{"email":"admin@example.com","password":"very-strong-password","full_name":"Admin","studio_name":"Studio"}`)
	request := httptest.NewRequest(http.MethodPost, "/register", bytes.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	response, err := app.Test(request)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != fiber.StatusCreated {
		t.Fatalf("expected development bootstrap to return 201, got %d", response.StatusCode)
	}
	var user models.User
	if err := db.Where("email = ?", "admin@example.com").First(&user).Error; err != nil {
		t.Fatal(err)
	}
	if user.Role != "admin" {
		t.Fatalf("expected bootstrap user to be admin, got %s", user.Role)
	}

	productionApp := fiber.New()
	productionHandler := NewHandler(db, &config.Config{Environment: "production"}, services.NewDriveService(""))
	productionApp.Post("/register", productionHandler.Register)
	request = httptest.NewRequest(http.MethodPost, "/register", bytes.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	response, err = productionApp.Test(request)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != fiber.StatusForbidden {
		t.Fatalf("expected production registration to return 403, got %d", response.StatusCode)
	}
}

func TestMarkGallerySent(t *testing.T) {
	app, db := bookingTestApp(t)
	h := NewHandler(db, &config.Config{JWTSecret: "secret"}, services.NewDriveService(""))
	app.Patch("/studio/galleries/:slug/mark-sent", h.MarkGallerySent)

	gallery := models.Gallery{
		Title: "Test Gallery",
		Slug:  "test-gallery-sent-slug",
	}
	db.Create(&gallery)

	req := httptest.NewRequest(http.MethodPatch, "/studio/galleries/test-gallery-sent-slug/mark-sent", nil)
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", resp.StatusCode)
	}

	var updated models.Gallery
	db.Where("slug = ?", "test-gallery-sent-slug").First(&updated)
	if updated.GallerySentAt == nil {
		t.Fatal("expected GallerySentAt to be set")
	}

	req2 := httptest.NewRequest(http.MethodPatch, "/studio/galleries/test-gallery-sent-slug/mark-sent", nil)
	resp2, err := app.Test(req2)
	if err != nil {
		t.Fatal(err)
	}
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK on re-sending, got %d", resp2.StatusCode)
	}
	db.Where("slug = ?", "test-gallery-sent-slug").First(&updated)
	if updated.Status != "active" {
		t.Fatalf("expected status to be active after re-sending, got %s", updated.Status)
	}
}

func TestRescheduleBooking(t *testing.T) {
	app, db := bookingTestApp(t)
	h := NewHandler(db, &config.Config{JWTSecret: "secret"}, services.NewDriveService(""))
	app.Patch("/studio/bookings/:code/reschedule", h.RescheduleBooking)

	resp := postBookingAt(t, app, "Reschedule User", "2099-09-01", "08")
	var created struct {
		Booking struct {
			Code string `json:"code"`
		} `json:"booking"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}

	// Reschedule to a new date and hour
	body, _ := json.Marshal(map[string]string{
		"session_date":     "2099-09-02",
		"session_hour":     "14",
		"session_location": "Pantai Losari",
	})
	req := httptest.NewRequest(http.MethodPatch, "/studio/bookings/"+created.Booking.Code+"/reschedule", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resResp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	if resResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", resResp.StatusCode)
	}

	var updated models.Booking
	db.Where("code = ?", created.Booking.Code).First(&updated)
	if updated.SessionDate != "2099-09-02" || updated.SessionHour != "14" || updated.SessionLocation != "Pantai Losari" {
		t.Fatalf("reschedule mismatch: date=%s hour=%s loc=%s", updated.SessionDate, updated.SessionHour, updated.SessionLocation)
	}
}

func TestGetDailySchedule(t *testing.T) {
	app, db := bookingTestApp(t)
	h := NewHandler(db, &config.Config{JWTSecret: "secret"}, services.NewDriveService(""))
	app.Get("/studio/schedule", h.GetDailySchedule)

	// Create 3 bookings on the same date: 2099-10-20
	postBookingAt(t, app, "Client A", "2099-10-20", "08")
	postBookingAt(t, app, "Client B", "2099-10-20", "10")
	postBookingAt(t, app, "Client C", "2099-10-20", "13")
	// And 1 on another date
	postBookingAt(t, app, "Client D", "2099-10-21", "09")

	req := httptest.NewRequest(http.MethodGet, "/studio/schedule?date=2099-10-20&month=2099-10", nil)
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", resp.StatusCode)
	}

	var result struct {
		Date           string           `json:"date"`
		Month          string           `json:"month"`
		TotalClients   int              `json:"total_clients"`
		Bookings       []models.Booking `json:"bookings"`
		MonthlySummary map[string]int   `json:"monthly_summary"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}

	if result.TotalClients != 3 {
		t.Fatalf("expected 3 clients for 2099-10-20, got %d", result.TotalClients)
	}
	if len(result.Bookings) != 3 {
		t.Fatalf("expected 3 bookings in list, got %d", len(result.Bookings))
	}
	if result.MonthlySummary["2099-10-20"] != 3 {
		t.Fatalf("expected monthly summary count 3 for 2099-10-20, got %d", result.MonthlySummary["2099-10-20"])
	}
	if result.MonthlySummary["2099-10-21"] != 1 {
		t.Fatalf("expected monthly summary count 1 for 2099-10-21, got %d", result.MonthlySummary["2099-10-21"])
	}
}

func TestBookingOneHourBufferBeforeAndAfter(t *testing.T) {
	app, db := bookingTestApp(t)
	h := NewHandler(db, &config.Config{JWTSecret: "secret"}, services.NewDriveService(""))
	app.Patch("/studio/bookings/:code/reschedule", h.RescheduleBooking)

	testDate := "2099-11-10"

	// 1. Client books at 15:00 (jam 3 sore)
	resp := postBookingAt(t, app, "Client 15", testDate, "15")
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected booking at 15:00 to succeed, got %d", resp.StatusCode)
	}

	// 2. Check availability: jam 2 (14:00) and jam 4 (16:00) must be full (available: false, remaining: 0)
	req := httptest.NewRequest(http.MethodGet, "/availability?date="+testDate, nil)
	availResp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	if availResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK from availability, got %d", availResp.StatusCode)
	}

	var availResult struct {
		Slots []struct {
			Hour      string `json:"hour"`
			Remaining int64  `json:"remaining"`
			Available bool   `json:"available"`
		} `json:"slots"`
	}
	if err := json.NewDecoder(availResp.Body).Decode(&availResult); err != nil {
		t.Fatal(err)
	}

	slotMap := make(map[string]struct {
		Remaining int64
		Available bool
	})
	for _, s := range availResult.Slots {
		slotMap[s.Hour] = struct {
			Remaining int64
			Available bool
		}{Remaining: s.Remaining, Available: s.Available}
	}

	// 14:00 (1 jam sebelum 15:00) must be full
	if slotMap["14"].Available || slotMap["14"].Remaining != 0 {
		t.Fatalf("expected hour 14 to be full, got available=%v, remaining=%d", slotMap["14"].Available, slotMap["14"].Remaining)
	}
	// 15:00 (the booked slot) must be full
	if slotMap["15"].Available || slotMap["15"].Remaining != 0 {
		t.Fatalf("expected hour 15 to be full, got available=%v, remaining=%d", slotMap["15"].Available, slotMap["15"].Remaining)
	}
	// 16:00 (1 jam sesudah 15:00) must be full
	if slotMap["16"].Available || slotMap["16"].Remaining != 0 {
		t.Fatalf("expected hour 16 to be full, got available=%v, remaining=%d", slotMap["16"].Available, slotMap["16"].Remaining)
	}
	// 13:00 (2 jam sebelum 15:00) must be available
	if !slotMap["13"].Available || slotMap["13"].Remaining != 1 {
		t.Fatalf("expected hour 13 to be available, got available=%v, remaining=%d", slotMap["13"].Available, slotMap["13"].Remaining)
	}
	// 17:00 (2 jam sesudah 15:00) must be available
	if !slotMap["17"].Available || slotMap["17"].Remaining != 1 {
		t.Fatalf("expected hour 17 to be available, got available=%v, remaining=%d", slotMap["17"].Available, slotMap["17"].Remaining)
	}

	// 3. Attempting to book at 14:00 must be rejected with 409 Conflict
	resp14 := postBookingAt(t, app, "Client 14", testDate, "14")
	if resp14.StatusCode != http.StatusConflict {
		t.Fatalf("expected booking at 14:00 to conflict (409), got %d", resp14.StatusCode)
	}

	// 4. Attempting to book at 16:00 must be rejected with 409 Conflict
	resp16 := postBookingAt(t, app, "Client 16", testDate, "16")
	if resp16.StatusCode != http.StatusConflict {
		t.Fatalf("expected booking at 16:00 to conflict (409), got %d", resp16.StatusCode)
	}

	// 5. Attempting to book at 15:00 again must be rejected with 409 Conflict
	resp15 := postBookingAt(t, app, "Client 15 Duplicate", testDate, "15")
	if resp15.StatusCode != http.StatusConflict {
		t.Fatalf("expected booking at 15:00 duplicate to conflict (409), got %d", resp15.StatusCode)
	}

	// 6. Booking at 13:00 must succeed
	resp13 := postBookingAt(t, app, "Client 13", testDate, "13")
	if resp13.StatusCode != http.StatusCreated {
		t.Fatalf("expected booking at 13:00 to succeed, got %d", resp13.StatusCode)
	}

	// 7. Booking at 17:00 must succeed
	resp17 := postBookingAt(t, app, "Client 17", testDate, "17")
	if resp17.StatusCode != http.StatusCreated {
		t.Fatalf("expected booking at 17:00 to succeed, got %d", resp17.StatusCode)
	}

	var created17 struct {
		Booking struct {
			Code string `json:"code"`
		} `json:"booking"`
	}
	json.NewDecoder(resp17.Body).Decode(&created17)

	// 8. Rescheduling Client 17 to 16:00 (conflicts with 15:00) must return 409
	rescheduleBody, _ := json.Marshal(map[string]string{
		"session_date": testDate,
		"session_hour": "16",
	})
	patchReq := httptest.NewRequest(http.MethodPatch, "/studio/bookings/"+created17.Booking.Code+"/reschedule", bytes.NewReader(rescheduleBody))
	patchReq.Header.Set("Content-Type", "application/json")
	patchResp, err := app.Test(patchReq)
	if err != nil {
		t.Fatal(err)
	}
	if patchResp.StatusCode != http.StatusConflict {
		t.Fatalf("expected reschedule to 16:00 to conflict (409), got %d", patchResp.StatusCode)
	}

	// 9. Rescheduling Client 17 to 19:00 (clean slot) must succeed
	rescheduleBody19, _ := json.Marshal(map[string]string{
		"session_date": testDate,
		"session_hour": "19",
	})
	patchReq19 := httptest.NewRequest(http.MethodPatch, "/studio/bookings/"+created17.Booking.Code+"/reschedule", bytes.NewReader(rescheduleBody19))
	patchReq19.Header.Set("Content-Type", "application/json")
	patchResp19, err := app.Test(patchReq19)
	if err != nil {
		t.Fatal(err)
	}
	if patchResp19.StatusCode != http.StatusOK {
		t.Fatalf("expected reschedule to 19:00 to succeed (200), got %d", patchResp19.StatusCode)
	}
}




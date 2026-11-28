package handlers

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"kleiora-backend/internal/config"
	"kleiora-backend/internal/models"
	"kleiora-backend/internal/services"

	"github.com/glebarez/sqlite"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

func setupPromoTestApp(t *testing.T) (*fiber.App, *gorm.DB) {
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

	setting := models.PromoSetting{
		ID:                     1,
		EarlyBirdEnabled:       true,
		EarlyBirdMinDays:       14,
		ReferralEnabled:        true,
		MaxReferralsPerBooking: 3,
		RequireSocialFollow:    true,
		InstagramUsername:      "kleiora.grads",
		TikTokUsername:         "kleiora.tiktok",
	}
	if err := db.Create(&setting).Error; err != nil {
		t.Fatal(err)
	}

	pkgs := []models.Package{
		{Code: "gold", Name: "Gold Package", Price: 300000, PromoEnabled: true, PromoDiscount: 0, ReferralCashback: 0, ReferralExtraPhotos: 5, EditedPhotos: 20, IsActive: true},
		{Code: "platinum", Name: "Platinum Package", Price: 400000, PromoEnabled: true, PromoDiscount: 25000, ReferralCashback: 15000, ReferralExtraPhotos: 0, EditedPhotos: 35, IsActive: true},
		{Code: "exclusive", Name: "Exclusive Package", Price: 600000, PromoEnabled: true, PromoDiscount: 40000, ReferralCashback: 25000, ReferralExtraPhotos: 0, EditedPhotos: 50, IsActive: true},
		{Code: "disabled-promo", Name: "Couple Platinum", Price: 600000, PromoEnabled: false, PromoDiscount: 25000, ReferralCashback: 15000, ReferralExtraPhotos: 0, EditedPhotos: 50, IsActive: true},
	}
	for _, p := range pkgs {
		if err := db.Create(&p).Error; err != nil {
			t.Fatal(err)
		}
	}

	uploadDir := t.TempDir()
	h := NewHandler(db, &config.Config{JWTSecret: "test-secret", UploadDir: uploadDir, PaymentProofDir: uploadDir + "/.private/payment-proofs", Environment: "development"}, services.NewDriveService(""))
	app := fiber.New()
	app.Get("/promo-settings", h.GetPromoSettings)
	app.Get("/referrals/validate", h.ValidateReferralCode)
	app.Post("/bookings", h.CreateBooking)
	app.Post("/bookings/:code/payment-proof", h.UploadPaymentProof)
	app.Get("/studio/bookings/:code/payment-proof", h.ViewPaymentProof)
	app.Patch("/studio/bookings/:code/verify-payment", h.VerifyBookingPayment)
	return app, db
}

func TestPromoComboGoldAndPlatinumReferrals(t *testing.T) {
	app, db := setupPromoTestApp(t)
	futureEarlyDate := makassarToday().AddDate(0, 0, 20).Format("2006-01-02")
	nearDate := makassarToday().AddDate(0, 0, 3).Format("2006-01-02")

	// 1. Missing social follow must be rejected when RequireSocialFollow is true
	missingSocialBody, _ := json.Marshal(map[string]any{
		"package_code":     "gold",
		"full_name":        "Ani",
		"campus_name":      "UNHAS",
		"whatsapp":         "081111111111",
		"session_date":     futureEarlyDate,
		"session_hour":     "08",
		"session_location": "Pantai Losari",
		"payment_type":     "full",
		"payment_method":   "transfer",
	})
	req := httptest.NewRequest("POST", "/bookings", bytes.NewReader(missingSocialBody))
	req.Header.Set("Content-Type", "application/json")
	resp, _ := app.Test(req)
	if resp.StatusCode != 400 {
		t.Fatalf("expected 400 when social follow missing, got %d", resp.StatusCode)
	}

	// 2. Ani books Gold (H-20): Gold has 0 early bird discount -> pays full 300,000
	aniPayload := map[string]any{
		"package_code":     "gold",
		"full_name":        "Ani Wisuda",
		"campus_name":      "UNHAS",
		"whatsapp":         "081111111111",
		"social_platform":  "instagram",
		"social_username":  "ani.wisuda",
		"social_followed":  true,
		"session_date":     futureEarlyDate,
		"session_hour":     "08",
		"session_location": "Pantai Losari",
		"payment_type":     "full",
		"payment_method":   "transfer",
	}
	respAni := paymentRequest(t, app, "POST", "/bookings", "", aniPayload)
	if respAni.StatusCode != 201 {
		t.Fatalf("expected Ani booking 201, got %d", respAni.StatusCode)
	}
	var aniRes struct {
		Booking models.Booking `json:"booking"`
		Token   string         `json:"access_token"`
	}
	json.NewDecoder(respAni.Body).Decode(&aniRes)
	if aniRes.Booking.AmountDue != 300000 || aniRes.Booking.DiscountAmount != 0 {
		t.Fatalf("expected Gold full price 300000 without discount, got amount=%d discount=%d", aniRes.Booking.AmountDue, aniRes.Booking.DiscountAmount)
	}
	if aniRes.Booking.SocialUsername != "@ani.wisuda" {
		t.Fatalf("expected normalized @ani.wisuda, got %s", aniRes.Booking.SocialUsername)
	}

	// Verify Ani's manual payment so her referral code becomes active
	uploadManualProof(t, app, aniRes.Booking, aniRes.Token, "transfer")
	proofResp, _ := app.Test(httptest.NewRequest("GET", "/studio/bookings/"+aniRes.Booking.Code+"/payment-proof", nil))
	proofVer := proofResp.Header.Get(paymentProofVersionHeader)
	verifyReq := httptest.NewRequest("PATCH", "/studio/bookings/"+aniRes.Booking.Code+"/verify-payment", nil)
	verifyReq.Header.Set(paymentProofVersionHeader, proofVer)
	if vResp, _ := app.Test(verifyReq); vResp.StatusCode != 200 {
		t.Fatalf("expected Ani verify 200, got %d", vResp.StatusCode)
	}

	// 3. Friend B (Budi) books Platinum (H-20 Early Bird + Ani's Referral):
	// Discount must NOT double (stays 25,000 -> 375,000), and once verified Ani gets 15,000 cashback!
	budiDate := makassarToday().AddDate(0, 0, 21).Format("2006-01-02")
	budiPayload := map[string]any{
		"package_code":     "platinum",
		"full_name":        "Budi Santoso",
		"campus_name":      "UNHAS",
		"whatsapp":         "082222222222",
		"social_platform":  "tiktok",
		"social_username":  "@budi.tt",
		"social_followed":  true,
		"referral_code":    aniRes.Booking.Code,
		"session_date":     budiDate,
		"session_hour":     "10",
		"session_location": "CPI Makassar",
		"payment_type":     "full",
		"payment_method":   "transfer",
	}
	respBudi := paymentRequest(t, app, "POST", "/bookings", "", budiPayload)
	if respBudi.StatusCode != 201 {
		t.Fatalf("expected Budi booking 201, got %d", respBudi.StatusCode)
	}
	var budiRes struct {
		Booking models.Booking `json:"booking"`
		Token   string         `json:"access_token"`
	}
	json.NewDecoder(respBudi.Body).Decode(&budiRes)
	if budiRes.Booking.DiscountAmount != 25000 || budiRes.Booking.AmountDue != 375000 {
		t.Fatalf("expected Platinum discounted to 375000 (discount 25000), got amount=%d discount=%d", budiRes.Booking.AmountDue, budiRes.Booking.DiscountAmount)
	}

	uploadManualProof(t, app, budiRes.Booking, budiRes.Token, "transfer")
	proofRespBudi, _ := app.Test(httptest.NewRequest("GET", "/studio/bookings/"+budiRes.Booking.Code+"/payment-proof", nil))
	verifyBudi := httptest.NewRequest("PATCH", "/studio/bookings/"+budiRes.Booking.Code+"/verify-payment", nil)
	verifyBudi.Header.Set(paymentProofVersionHeader, proofRespBudi.Header.Get(paymentProofVersionHeader))
	if vResp, _ := app.Test(verifyBudi); vResp.StatusCode != 200 {
		t.Fatalf("expected Budi verify 200, got %d", vResp.StatusCode)
	}

	var aniAfterBudi models.Booking
	db.First(&aniAfterBudi, aniRes.Booking.ID)
	if aniAfterBudi.EarnedReferralCashback != 15000 || aniAfterBudi.BonusEditedPhotos != 0 || aniAfterBudi.ReferralCount != 1 {
		t.Fatalf("expected Ani to earn 15000 cashback and 0 extra photos after Platinum friend, got cashback=%d bonusPhotos=%d count=%d",
			aniAfterBudi.EarnedReferralCashback, aniAfterBudi.BonusEditedPhotos, aniAfterBudi.ReferralCount)
	}

	// 4. Friend C (Citra) books Gold using Ani's Referral (H-3):
	// Citra pays 300,000 + gets +5 extra edited photos; once verified, Ani ALSO gets +5 extra edited photos (0 cashback)!
	citraPayload := map[string]any{
		"package_code":     "gold",
		"full_name":        "Citra Dewi",
		"campus_name":      "UNM",
		"whatsapp":         "083333333333",
		"social_platform":  "instagram",
		"social_username":  "citra.ig",
		"social_followed":  true,
		"referral_code":    aniRes.Booking.Code,
		"session_date":     nearDate,
		"session_hour":     "14",
		"session_location": "UNM Pinisi",
		"payment_type":     "full",
		"payment_method":   "transfer",
	}
	respCitra := paymentRequest(t, app, "POST", "/bookings", "", citraPayload)
	if respCitra.StatusCode != 201 {
		t.Fatalf("expected Citra booking 201, got %d", respCitra.StatusCode)
	}
	var citraRes struct {
		Booking models.Booking `json:"booking"`
		Token   string         `json:"access_token"`
	}
	json.NewDecoder(respCitra.Body).Decode(&citraRes)
	if citraRes.Booking.AmountDue != 300000 || citraRes.Booking.BonusEditedPhotos != 5 {
		t.Fatalf("expected Citra Gold to pay 300000 and get +5 bonus photos, got amount=%d bonus=%d", citraRes.Booking.AmountDue, citraRes.Booking.BonusEditedPhotos)
	}

	uploadManualProof(t, app, citraRes.Booking, citraRes.Token, "transfer")
	proofRespCitra, _ := app.Test(httptest.NewRequest("GET", "/studio/bookings/"+citraRes.Booking.Code+"/payment-proof", nil))
	verifyCitra := httptest.NewRequest("PATCH", "/studio/bookings/"+citraRes.Booking.Code+"/verify-payment", nil)
	verifyCitra.Header.Set(paymentProofVersionHeader, proofRespCitra.Header.Get(paymentProofVersionHeader))
	if vResp, _ := app.Test(verifyCitra); vResp.StatusCode != 200 {
		t.Fatalf("expected Citra verify 200, got %d", vResp.StatusCode)
	}

	var aniAfterCitra models.Booking
	db.First(&aniAfterCitra, aniRes.Booking.ID)
	if aniAfterCitra.EarnedReferralCashback != 15000 || aniAfterCitra.BonusEditedPhotos != 5 || aniAfterCitra.ReferralCount != 2 {
		t.Fatalf("expected Ani to have 15000 cashback + 5 bonus photos + count 2, got cashback=%d bonusPhotos=%d count=%d",
			aniAfterCitra.EarnedReferralCashback, aniAfterCitra.BonusEditedPhotos, aniAfterCitra.ReferralCount)
	}

	// 5. Package with PromoEnabled=false must NOT receive discount even if H-25 + Referral
	offDate := makassarToday().AddDate(0, 0, 25).Format("2006-01-02")
	offPayload := map[string]any{
		"package_code":     "disabled-promo",
		"full_name":        "Dodi Off",
		"campus_name":      "UNHAS",
		"whatsapp":         "084444444444",
		"social_platform":  "instagram",
		"social_username":  "dodi.ig",
		"social_followed":  true,
		"referral_code":    aniRes.Booking.Code,
		"session_date":     offDate,
		"session_hour":     "16",
		"session_location": "Pantai Losari",
		"payment_type":     "full",
		"payment_method":   "transfer",
	}
	respOff := paymentRequest(t, app, "POST", "/bookings", "", offPayload)
	if respOff.StatusCode != 201 {
		t.Fatalf("expected Dodi booking 201, got %d", respOff.StatusCode)
	}
	var offRes struct {
		Booking models.Booking `json:"booking"`
	}
	json.NewDecoder(respOff.Body).Decode(&offRes)
	if offRes.Booking.DiscountAmount != 0 || offRes.Booking.AmountDue != 600000 {
		t.Fatalf("expected disabled-promo package to pay full 600000, got amount=%d discount=%d", offRes.Booking.AmountDue, offRes.Booking.DiscountAmount)
	}

	// Ensure time import is used if needed
	_ = time.Now()
}

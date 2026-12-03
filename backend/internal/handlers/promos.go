package handlers

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"kleiora-backend/internal/models"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func defaultPromoSetting() models.PromoSetting {
	return models.PromoSetting{
		ID:                     1,
		EarlyBirdEnabled:       true,
		EarlyBirdMinDays:       14,
		ReferralEnabled:        true,
		MaxReferralsPerBooking: 3,
		RequireSocialFollow:    false,
		InstagramUsername:      "kleiora.grads",
		TikTokUsername:         "kleiora.grads",
	}
}

func (h *Handler) getPromoSettings() models.PromoSetting {
	var setting models.PromoSetting
	if err := h.db.First(&setting, 1).Error; err != nil {
		return defaultPromoSetting()
	}
	if setting.EarlyBirdMinDays <= 0 {
		setting.EarlyBirdMinDays = 0
		setting.EarlyBirdEnabled = false
	}
	if setting.MaxReferralsPerBooking <= 0 {
		setting.MaxReferralsPerBooking = 0
		setting.ReferralEnabled = false
	}
	return setting
}

func normalizeWhatsAppDigits(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		if unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	digits := b.String()
	if strings.HasPrefix(digits, "62") {
		digits = "0" + digits[2:]
	}
	return digits
}

func normalizeSocialHandle(raw string) string {
	cleaned := strings.TrimSpace(raw)
	cleaned = strings.TrimPrefix(cleaned, "@")
	cleaned = strings.TrimSpace(cleaned)
	if cleaned == "" {
		return ""
	}
	return "@" + cleaned
}

func daysUntilSession(sessionDate string) int {
	date, err := time.Parse("2006-01-02", sessionDate)
	if err != nil {
		return 0
	}
	today := makassarToday()
	todayUTC := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	return int(date.Sub(todayUTC) / (24 * time.Hour))
}

func maskFirstName(fullName string) string {
	fields := strings.Fields(strings.TrimSpace(fullName))
	if len(fields) == 0 {
		return "Teman"
	}
	return fields[0]
}

func (h *Handler) validateReferralTarget(rawCode string, buyerWhatsApp string, settings models.PromoSetting) (*models.Booking, error) {
	code := strings.ToUpper(strings.TrimSpace(rawCode))
	if code == "" {
		return nil, nil
	}
	if !settings.ReferralEnabled {
		return nil, fiber.NewError(fiber.StatusBadRequest, "Promo kode referral sedang tidak aktif")
	}

	var referrer models.Booking
	if err := h.db.Where("code = ?", code).First(&referrer).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fiber.NewError(fiber.StatusBadRequest, "Kode referral tidak ditemukan")
		}
		return nil, fiber.NewError(fiber.StatusInternalServerError, "Gagal memeriksa kode referral")
	}

	if referrer.PaymentStatus != "verified" || referrer.Status == "cancelled" || referrer.Status == "expired" {
		return nil, fiber.NewError(fiber.StatusBadRequest, "Kode referral belum aktif (pembayaran pengajak harus sudah terverifikasi)")
	}

	if buyerWhatsApp != "" && normalizeWhatsAppDigits(referrer.WhatsApp) == normalizeWhatsAppDigits(buyerWhatsApp) {
		return nil, fiber.NewError(fiber.StatusBadRequest, "Tidak dapat menggunakan kode referral dari nomor WhatsApp sendiri")
	}

	if referrer.ReferralCount >= settings.MaxReferralsPerBooking {
		return nil, fiber.NewError(fiber.StatusBadRequest, fmt.Sprintf("Kuota kode referral ini sudah penuh (maksimal %d teman)", settings.MaxReferralsPerBooking))
	}

	return &referrer, nil
}

type bookingPromoOutcome struct {
	DiscountAmount    int64
	BonusEditedPhotos int
	PromoType         string
	ReferredByCode    string
}

func (h *Handler) evaluateBookingPromo(pkg models.Package, basePrice int64, sessionDate string, referralCode string, buyerWhatsApp string, settings models.PromoSetting) (bookingPromoOutcome, error) {
	var out bookingPromoOutcome

	referrer, err := h.validateReferralTarget(referralCode, buyerWhatsApp, settings)
	if err != nil {
		return out, err
	}
	hasReferral := referrer != nil
	if hasReferral {
		out.ReferredByCode = referrer.Code
	}

	var pkgDiscount int64
	var pkgExtraPhotos int
	if pkg.PromoEnabled {
		pkgDiscount = pkg.PromoDiscount
		pkgExtraPhotos = pkg.ReferralExtraPhotos
	}

	daysUntil := daysUntilSession(sessionDate)
	hasEarlyBird := settings.EarlyBirdEnabled && daysUntil >= settings.EarlyBirdMinDays && pkgDiscount > 0

	switch {
	case hasEarlyBird && hasReferral:
		out.PromoType = "early_bird+referral"
		out.DiscountAmount = pkgDiscount
	case hasEarlyBird:
		out.PromoType = "early_bird"
		out.DiscountAmount = pkgDiscount
	case hasReferral:
		out.PromoType = "referral"
		if pkgDiscount > 0 {
			out.DiscountAmount = pkgDiscount
		} else if pkgExtraPhotos > 0 {
			out.BonusEditedPhotos = pkgExtraPhotos
		}
	}

	if out.DiscountAmount < 0 || out.DiscountAmount >= basePrice {
		out.DiscountAmount = 0
	}

	return out, nil
}

// creditReferrerOnVerification credits the referrer once the invited friend's
// payment transitions to verified. Must be called inside an active transaction.
func (h *Handler) creditReferrerOnVerification(tx *gorm.DB, friendBooking *models.Booking) error {
	if friendBooking.ReferredByCode == "" || friendBooking.ReferrerRewardApplied {
		return nil
	}

	var setting models.PromoSetting
	if err := tx.First(&setting, 1).Error; err != nil {
		setting = defaultPromoSetting()
	}
	if !setting.ReferralEnabled {
		return nil
	}
	if setting.MaxReferralsPerBooking < 1 {
		setting.MaxReferralsPerBooking = 3
	}

	var pkg models.Package
	if friendBooking.Package.ID != 0 {
		pkg = friendBooking.Package
	} else {
		if err := tx.First(&pkg, friendBooking.PackageID).Error; err != nil {
			return err
		}
	}

	if !pkg.PromoEnabled {
		return nil
	}

	var referrer models.Booking
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("code = ? AND payment_status = ? AND status NOT IN ?", friendBooking.ReferredByCode, "verified", []string{"cancelled", "expired"}).
		First(&referrer).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}

	// Mark friend booking as processed first (guarded against duplicate calls).
	claimRes := tx.Model(&models.Booking{}).
		Where("id = ? AND referrer_reward_applied = ?", friendBooking.ID, false).
		Update("referrer_reward_applied", true)
	if claimRes.Error != nil {
		return claimRes.Error
	}
	if claimRes.RowsAffected == 0 {
		return nil
	}
	friendBooking.ReferrerRewardApplied = true

	if referrer.ReferralCount >= setting.MaxReferralsPerBooking {
		return nil
	}

	var cashbackToAdd int64
	var extraPhotosToAdd int
	if pkg.PromoDiscount > 0 {
		cashbackToAdd = pkg.ReferralCashback
	} else {
		extraPhotosToAdd = pkg.ReferralExtraPhotos
	}

	updates := map[string]any{
		"referral_count":           referrer.ReferralCount + 1,
		"earned_referral_cashback": referrer.EarnedReferralCashback + cashbackToAdd,
		"bonus_edited_photos":      referrer.BonusEditedPhotos + extraPhotosToAdd,
	}
	if err := tx.Model(&referrer).Updates(updates).Error; err != nil {
		return err
	}

	// If referrer already has an active gallery with a finite quota, add the extra photo quota automatically.
	if extraPhotosToAdd > 0 {
		tx.Model(&models.Gallery{}).
			Where("booking_id = ? AND max_selection > 0", referrer.ID).
			Update("max_selection", gorm.Expr("max_selection + ?", extraPhotosToAdd))
	}

	return nil
}

func (h *Handler) GetPromoSettings(c *fiber.Ctx) error {
	return c.JSON(h.getPromoSettings())
}

func (h *Handler) UpdatePromoSettings(c *fiber.Ctx) error {
	var input struct {
		EarlyBirdEnabled       bool   `json:"early_bird_enabled"`
		EarlyBirdMinDays       int    `json:"early_bird_min_days"`
		ReferralEnabled        bool   `json:"referral_enabled"`
		MaxReferralsPerBooking int    `json:"max_referrals_per_booking"`
		RequireSocialFollow    bool   `json:"require_social_follow"`
		InstagramUsername      string `json:"instagram_username"`
		TikTokUsername         string `json:"tiktok_username"`
	}
	if err := c.BodyParser(&input); err != nil {
		return apiError(c, fiber.StatusBadRequest, "Data pengaturan promo tidak valid")
	}
	if input.EarlyBirdMinDays < 0 || input.EarlyBirdMinDays > 365 {
		return apiError(c, fiber.StatusBadRequest, "Minimal hari Early Bird harus antara 0 sampai 365 hari")
	}
	if input.MaxReferralsPerBooking < 0 || input.MaxReferralsPerBooking > 50 {
		return apiError(c, fiber.StatusBadRequest, "Maksimal teman referral harus antara 0 sampai 50 orang")
	}
	if input.EarlyBirdMinDays == 0 {
		input.EarlyBirdEnabled = false
	}
	if input.MaxReferralsPerBooking == 0 {
		input.ReferralEnabled = false
	}

	ig := strings.TrimPrefix(strings.TrimSpace(input.InstagramUsername), "@")
	tt := strings.TrimPrefix(strings.TrimSpace(input.TikTokUsername), "@")
	if ig == "" {
		ig = "kleiora.grads"
	}
	if tt == "" {
		tt = "kleiora.grads"
	}

	setting := models.PromoSetting{
		ID:                     1,
		EarlyBirdEnabled:       input.EarlyBirdEnabled,
		EarlyBirdMinDays:       input.EarlyBirdMinDays,
		ReferralEnabled:        input.ReferralEnabled,
		MaxReferralsPerBooking: input.MaxReferralsPerBooking,
		RequireSocialFollow:    input.RequireSocialFollow,
		InstagramUsername:      ig,
		TikTokUsername:         tt,
	}

	var existing models.PromoSetting
	if err := h.db.First(&existing, 1).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		if err := h.db.Create(&setting).Error; err != nil {
			return apiError(c, fiber.StatusInternalServerError, "Gagal menyimpan pengaturan promo")
		}
	} else if err != nil {
		return apiError(c, fiber.StatusInternalServerError, "Gagal memeriksa pengaturan promo")
	} else {
		if err := h.db.Model(&existing).Select(
			"EarlyBirdEnabled",
			"EarlyBirdMinDays",
			"ReferralEnabled",
			"MaxReferralsPerBooking",
			"RequireSocialFollow",
			"InstagramUsername",
			"TikTokUsername",
		).Updates(setting).Error; err != nil {
			return apiError(c, fiber.StatusInternalServerError, "Gagal memperbarui pengaturan promo")
		}
	}

	return c.JSON(h.getPromoSettings())
}

func (h *Handler) ValidateReferralCode(c *fiber.Ctx) error {
	code := strings.TrimSpace(c.Query("code"))
	whatsapp := strings.TrimSpace(c.Query("whatsapp"))
	if code == "" {
		return apiError(c, fiber.StatusBadRequest, "Masukkan kode referral terlebih dahulu")
	}

	settings := h.getPromoSettings()
	referrer, err := h.validateReferralTarget(code, whatsapp, settings)
	if err != nil {
		var httpErr *fiber.Error
		if errors.As(err, &httpErr) {
			return apiError(c, httpErr.Code, httpErr.Message)
		}
		return apiError(c, fiber.StatusBadRequest, err.Error())
	}

	remaining := settings.MaxReferralsPerBooking - referrer.ReferralCount
	if remaining < 0 {
		remaining = 0
	}

	return c.JSON(fiber.Map{
		"valid":          true,
		"code":           referrer.Code,
		"referrer_name":  maskFirstName(referrer.FullName),
		"remaining_uses": remaining,
	})
}

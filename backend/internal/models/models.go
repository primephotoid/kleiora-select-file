package models

import (
	"time"
)

type User struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	Email        string    `gorm:"size:191;uniqueIndex;not null" json:"email"`
	PasswordHash string    `gorm:"size:255;not null" json:"-"`
	FullName     string    `gorm:"size:191" json:"full_name"`
	StudioName   string    `gorm:"size:191" json:"studio_name"`
	Role         string    `gorm:"size:32;default:'photographer'" json:"role"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type Gallery struct {
	ID             uint       `gorm:"primaryKey" json:"id"`
	Slug           string     `gorm:"size:191;uniqueIndex;not null" json:"slug"`
	PhotographerID uint       `gorm:"not null" json:"photographer_id"`
	BookingID      *uint      `gorm:"index" json:"booking_id,omitempty"`
	DriveFolderID  string     `gorm:"size:255;not null" json:"drive_folder_id"`
	Title          string     `gorm:"size:255;not null" json:"title"`
	ClientName     string     `gorm:"size:191" json:"client_name"`
	ClientEmail    string     `gorm:"size:191" json:"client_email"`
	MaxSelection   int        `gorm:"default:0" json:"max_selection"`         // 0 = unlimited
	Status         string     `gorm:"size:32;default:'active'" json:"status"` // active, submitted, archived
	Photos         []Photo    `gorm:"foreignKey:GalleryID" json:"photos,omitempty"`
	Selection      *Selection `gorm:"foreignKey:GalleryID" json:"selection,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	ExpiresAt      *time.Time `json:"expires_at,omitempty"`
	GallerySentAt  *time.Time `json:"gallery_sent_at,omitempty"`
}

type Package struct {
	ID                  uint      `gorm:"primaryKey" json:"id"`
	Code                string    `gorm:"size:191;uniqueIndex;not null" json:"code"`
	Name                string    `gorm:"size:191;not null" json:"name"`
	Description         string    `gorm:"type:text" json:"description"`
	Price               int64     `gorm:"not null" json:"price"`
	PriceOutOfTown      int64     `gorm:"not null;default:0" json:"price_out_of_town"`
	PromoEnabled        bool      `gorm:"not null;default:false" json:"promo_enabled"`
	PromoDiscount       int64     `gorm:"not null;default:0" json:"promo_discount"`
	ReferralCashback    int64     `gorm:"not null;default:0" json:"referral_cashback"`
	ReferralExtraPhotos int       `gorm:"not null;default:0" json:"referral_extra_photos"`
	DurationHours       int       `gorm:"not null;default:1" json:"duration_hours"`
	DurationLabel       string    `gorm:"size:64" json:"duration_label,omitempty"`
	LocationCount       int       `gorm:"not null;default:1" json:"location_count"`
	EditedPhotos        int       `gorm:"not null;default:20" json:"edited_photos"`
	IncludesPrint       string    `gorm:"size:255" json:"includes_print,omitempty"`
	IncludesTeaser      bool      `json:"includes_teaser"`
	ImagePath           string    `gorm:"size:512" json:"image_path"`
	IsActive            bool      `gorm:"not null;default:true" json:"is_active"`
	SortOrder           int       `gorm:"not null;default:0" json:"sort_order"`
	CreatedAt           time.Time `json:"created_at"`
	UpdatedAt           time.Time `json:"updated_at"`
}

type PromoSetting struct {
	ID                     uint      `gorm:"primaryKey" json:"id"`
	EarlyBirdEnabled       bool      `gorm:"not null;default:true" json:"early_bird_enabled"`
	EarlyBirdMinDays       int       `gorm:"not null;default:14" json:"early_bird_min_days"`
	ReferralEnabled        bool      `gorm:"not null;default:true" json:"referral_enabled"`
	MaxReferralsPerBooking int       `gorm:"not null;default:3" json:"max_referrals_per_booking"`
	RequireSocialFollow    bool      `gorm:"not null;default:true" json:"require_social_follow"`
	InstagramUsername      string    `gorm:"size:128;not null;default:'kleiora.grads'" json:"instagram_username"`
	TikTokUsername         string    `gorm:"size:128;not null;default:'kleiora.grads'" json:"tiktok_username"`
	UpdatedAt              time.Time `json:"updated_at"`
}

type Portfolio struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	Title     string    `gorm:"size:255" json:"title"`
	ImagePath string    `gorm:"size:512;not null" json:"image_path"`
	IsActive  bool      `gorm:"not null;default:true" json:"is_active"`
	SortOrder int       `gorm:"not null;default:0" json:"sort_order"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type Review struct {
	ID         uint      `gorm:"primaryKey" json:"id"`
	ClientName string    `gorm:"size:191;not null" json:"client_name"`
	Rating     int       `gorm:"not null" json:"rating"` // 1-5
	Comment    string    `gorm:"type:text;not null" json:"comment"`
	IsApproved bool      `gorm:"not null;default:false" json:"is_approved"`
	CreatedAt  time.Time `json:"created_at"`
}

// BookingSequence stores the last human-readable booking number for each
// calendar year. A new row starts each year at 001; historical bookings stay.
type BookingSequence struct {
	Year      string    `gorm:"size:4;primaryKey" json:"year"`
	LastValue uint64    `gorm:"not null" json:"last_value"`
	UpdatedAt time.Time `json:"updated_at"`
}

type Booking struct {
	ID                     uint       `gorm:"primaryKey" json:"id"`
	Code                   string     `gorm:"size:191;uniqueIndex;not null" json:"code"`
	PackageID              uint       `gorm:"not null;index" json:"package_id"`
	Package                Package    `json:"package"`
	FullName               string     `gorm:"size:191;not null" json:"full_name"`
	CampusName             string     `gorm:"size:191;not null" json:"campus_name"`
	WhatsApp               string     `gorm:"size:32;not null" json:"whatsapp"`
	SocialPlatform         string     `gorm:"size:32" json:"social_platform,omitempty"`
	SocialUsername         string     `gorm:"size:128" json:"social_username,omitempty"`
	SessionDate            string     `gorm:"size:10;not null;index:idx_booking_slot" json:"session_date"`
	SessionHour            string     `gorm:"size:5;not null;index:idx_booking_slot" json:"session_hour"`
	SessionLocation        string     `gorm:"size:255;not null" json:"session_location"`
	PaymentType            string     `gorm:"size:32;not null;default:'full'" json:"payment_type"`
	BasePackagePrice       int64      `gorm:"not null;default:0" json:"base_package_price"`
	DiscountAmount         int64      `gorm:"not null;default:0" json:"discount_amount"`
	PromoType              string     `gorm:"size:32" json:"promo_type,omitempty"`
	ReferredByCode         string     `gorm:"size:191;index" json:"referred_by_code,omitempty"`
	BonusEditedPhotos      int        `gorm:"not null;default:0" json:"bonus_edited_photos"`
	EarnedReferralCashback int64      `gorm:"not null;default:0" json:"earned_referral_cashback"`
	ReferralCount          int        `gorm:"not null;default:0" json:"referral_count"`
	ReferrerRewardApplied  bool       `gorm:"not null;default:false" json:"-"`
	AmountDue              int64      `gorm:"not null" json:"amount_due"`
	PaidAmount             int64      `gorm:"not null;default:0" json:"paid_amount"`
	PaymentOrderID         *string    `gorm:"size:191;uniqueIndex" json:"payment_order_id,omitempty"`
	RequestID              *string    `gorm:"size:64;uniqueIndex" json:"-"`
	PaymentTransactionID   string     `gorm:"size:191" json:"-"`
	PaymentQRURL           string     `gorm:"type:text" json:"-"`
	PaymentExpiresAt       *time.Time `gorm:"index" json:"payment_expires_at,omitempty"`
	PaymentCheckedAt       *time.Time `json:"-"`
	PaymentMethod          string     `gorm:"size:64" json:"payment_method,omitempty"`
	PaymentProofPath       string     `gorm:"size:512" json:"-"`
	PaymentProofVersion    string     `gorm:"size:64" json:"-"`
	AccessTokenHash        string     `gorm:"size:64" json:"-"`
	PaymentStatus          string     `gorm:"size:32;not null;default:'pending'" json:"payment_status"`
	Status                 string     `gorm:"size:32;not null;default:'pending_payment';index" json:"status"`
	Notes                  string     `gorm:"type:text" json:"notes,omitempty"`
	CreatedAt              time.Time  `json:"created_at"`
	UpdatedAt              time.Time  `json:"updated_at"`
	VerifiedAt             *time.Time `json:"verified_at,omitempty"`
	ReminderSentAt         *time.Time `json:"reminder_sent_at,omitempty"`
	Gallery                *Gallery   `gorm:"foreignKey:BookingID" json:"gallery,omitempty"`
}

// PaymentNotice is written in the same transaction as verified payment.
// Telegram delivery is retried independently of webhook acknowledgement.
type PaymentNotice struct {
	ID        uint   `gorm:"primaryKey"`
	BookingID uint   `gorm:"uniqueIndex;not null"`
	Message   string `gorm:"type:text;not null"`
	SentAt    *time.Time
	CreatedAt time.Time
}

type Photo struct {
	ID           uint   `gorm:"primaryKey" json:"id"`
	GalleryID    uint   `gorm:"index" json:"gallery_id"`
	DriveFileID  string `gorm:"size:255;not null" json:"drive_file_id"`
	FileName     string `gorm:"size:255;not null" json:"file_name"`
	MimeType     string `gorm:"size:127" json:"mime_type"`
	ThumbnailURL string `gorm:"type:text" json:"thumbnail_url"`
	ViewURL      string `gorm:"type:text" json:"view_url"`
	Width        int    `json:"width,omitempty"`
	Height       int    `json:"height,omitempty"`
}

type Selection struct {
	ID            uint      `gorm:"primaryKey" json:"id"`
	GalleryID     uint      `gorm:"uniqueIndex;not null" json:"gallery_id"`
	SelectedFiles string    `gorm:"type:text" json:"selected_files"` // JSON string array of file names or Drive IDs
	TotalSelected int       `json:"total_selected"`
	ClientNotes   string    `gorm:"type:text" json:"client_notes"`
	SubmittedAt   time.Time `json:"submitted_at"`
}

type DriveFolderParseRequest struct {
	DriveURL string `json:"drive_url" binding:"required"`
}

type CreateGalleryRequest struct {
	Title        string `json:"title" binding:"required"`
	DriveURL     string `json:"drive_url" binding:"required"`
	ClientName   string `json:"client_name"`
	ClientEmail  string `json:"client_email"`
	MaxSelection int    `json:"max_selection"`
	BookingID    *uint  `json:"booking_id"`
}

type SubmitSelectionRequest struct {
	SelectedFiles []string `json:"selected_files" binding:"required"`
	ClientNotes   string   `json:"client_notes"`
}

type CreateBookingRequest struct {
	RequestID       string `json:"request_id"`
	PackageCode     string `json:"package_code"`
	FullName        string `json:"full_name"`
	CampusName      string `json:"campus_name"`
	WhatsApp        string `json:"whatsapp"`
	SocialPlatform  string `json:"social_platform"`
	SocialUsername  string `json:"social_username"`
	SocialFollowed  bool   `json:"social_followed"`
	ReferralCode    string `json:"referral_code"`
	SessionDate     string `json:"session_date"`
	SessionHour     string `json:"session_hour"`
	SessionLocation string `json:"session_location"`
	PaymentType     string `json:"payment_type"`
	PaymentMethod   string `json:"payment_method"`
	CustomDPAmount  int64  `json:"custom_dp_amount"`
	Notes           string `json:"notes"`
	IsOutOfTown     bool   `json:"is_out_of_town"`
}

type VisitorLog struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	SessionID string    `gorm:"size:128;index" json:"session_id"`
	Path      string    `gorm:"size:255;index" json:"path"`
	Action    string    `gorm:"size:64;default:'page_view'" json:"action"`
	CreatedAt time.Time `json:"created_at"`
}

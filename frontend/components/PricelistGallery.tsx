'use client';

import { useEffect, useState } from 'react';
import { createPortal } from 'react-dom';
import Link from 'next/link';
import { PackageItem, PromoSettings, formatRupiah, getImageUrl } from '@/lib/api';
import { Region, effectivePrice } from '@/lib/useRegion';
import {
  ArrowRight,
  CalendarClock,
  CheckCircle2,
  ChevronDown,
  Clock,
  Eye,
  Film,
  Gift,
  Images,
  MapPin,
  Printer,
  Sparkles,
  Users,
  X,
} from 'lucide-react';

interface Props {
  packages: PackageItem[];
  selectedCode?: string;
  onSelectPackage?: (code: string) => void;
  title?: string;
  subtitle?: string;
  region?: Region;
  promoSettings?: PromoSettings | null;
  showPromoBanner?: boolean;
}

function parsePackageDescription(raw?: string): {
  intro?: string;
  bullets: string[];
  paragraphs: string[];
} {
  if (!raw || !raw.trim()) {
    return { bullets: [], paragraphs: [] };
  }

  const trimmed = raw.trim();

  if (trimmed.includes('•')) {
    const parts = trimmed
      .split('•')
      .map((part) => part.trim())
      .filter(Boolean);
    const startsWithBullet = trimmed.startsWith('•');
    if (!startsWithBullet && parts.length > 1) {
      return {
        intro: parts[0],
        bullets: parts.slice(1),
        paragraphs: [],
      };
    }
    return {
      bullets: parts,
      paragraphs: [],
    };
  }

  const lines = trimmed
    .split(/\r?\n/)
    .map((line) => line.trim())
    .filter(Boolean);
  const hasDashBullets = lines.some((line) => /^[-*]\s+/.test(line));

  if (hasDashBullets) {
    let intro: string | undefined;
    const bullets: string[] = [];
    const paragraphs: string[] = [];

    lines.forEach((line, index) => {
      if (/^[-*]\s+/.test(line)) {
        bullets.push(line.replace(/^[-*]\s+/, '').trim());
      } else if (index === 0 && bullets.length === 0) {
        intro = line;
      } else {
        paragraphs.push(line);
      }
    });

    return { intro, bullets, paragraphs };
  }

  return {
    bullets: [],
    paragraphs: lines,
  };
}

function getPackageHighlights(pkg: PackageItem) {
  const durationText =
    pkg.duration_label ||
    (pkg.code === 'cinematic'
      ? '1 jam take'
      : `${pkg.duration_hours || 1} jam sesi foto`);

  const locationText =
    pkg.code === 'cinematic' ? 'Include edit' : `${pkg.location_count} lokasi`;

  const outputText =
    pkg.code === 'cinematic'
      ? '1x free revisi edit'
      : pkg.edited_photos > 0
      ? `${pkg.edited_photos} foto edited`
      : '1x free revisi edit';

  return { durationText, locationText, outputText };
}

export function PricelistGallery({
  packages,
  selectedCode,
  onSelectPackage,
  title,
  subtitle,
  region = 'makassar',
  promoSettings,
  showPromoBanner = true,
}: Props) {
  const [showAll, setShowAll] = useState(false);
  const [promoOpen, setPromoOpen] = useState(true);
  const [detailPackage, setDetailPackage] = useState<PackageItem | null>(null);

  useEffect(() => {
    if (!detailPackage) return;
    const previousOverflow = document.body.style.overflow;
    document.body.style.overflow = 'hidden';

    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        setDetailPackage(null);
      }
    };

    window.addEventListener('keydown', handleKeyDown);
    return () => {
      document.body.style.overflow = previousOverflow;
      window.removeEventListener('keydown', handleKeyDown);
    };
  }, [detailPackage]);

  if (!packages || packages.length === 0) return null;

  const visiblePackages = showAll ? packages : packages.slice(0, 4);
  const isOutOfTown = region === 'out_of_town';

  const earlyBirdOn = Boolean(promoSettings?.early_bird_enabled);
  const referralOn = Boolean(promoSettings?.referral_enabled);
  const anyGlobalPromoOn = earlyBirdOn || referralOn;

  const discountPackages = packages.filter(
    (p) => Boolean(p.promo_enabled) && (p.promo_discount || 0) > 0
  );
  const extraPhotoPackages = packages.filter(
    (p) =>
      Boolean(p.promo_enabled) &&
      (p.promo_discount || 0) <= 0 &&
      (p.referral_extra_photos || 0) > 0
  );

  const hasVisibleEarlyBird = earlyBirdOn && discountPackages.length > 0;
  const hasVisibleReferral =
    referralOn && (discountPackages.length > 0 || extraPhotoPackages.length > 0);
  const shouldRenderPromoBanner =
    showPromoBanner && Boolean(promoSettings) && (hasVisibleEarlyBird || hasVisibleReferral);

  const minDiscount = discountPackages.length
    ? Math.min(...discountPackages.map((p) => p.promo_discount || 0))
    : 0;
  const maxDiscount = discountPackages.length
    ? Math.max(...discountPackages.map((p) => p.promo_discount || 0))
    : 0;
  const maxCashback = discountPackages.length
    ? Math.max(...discountPackages.map((p) => p.referral_cashback || 0))
    : 0;
  const maxExtraPhotos =
    referralOn && extraPhotoPackages.length
      ? Math.max(...extraPhotoPackages.map((p) => p.referral_extra_photos || 0))
      : 0;

  const igHandle = (promoSettings?.instagram_username || 'kleiora.grads').replace(/^@+/, '');
  const ttHandle = (promoSettings?.tiktok_username || 'kleiora.grads').replace(/^@+/, '');

  const getPackagePromoState = (pkg: PackageItem) => {
    const hasDiscount =
      Boolean(pkg.promo_enabled) && (pkg.promo_discount || 0) > 0 && anyGlobalPromoOn;
    const hasExtraPhotos =
      Boolean(pkg.promo_enabled) &&
      (pkg.promo_discount || 0) <= 0 &&
      (pkg.referral_extra_photos || 0) > 0 &&
      referralOn;
    return { hasDiscount, hasExtraPhotos };
  };

  const renderDetailModal = () => {
    if (!detailPackage || typeof document === 'undefined') return null;

    const modalPrice = effectivePrice(detailPackage, region);
    const modalHasOutOfTownPrice = detailPackage.price_out_of_town > 0;
    const { durationText, locationText, outputText } =
      getPackageHighlights(detailPackage);
    const parsedDesc = parsePackageDescription(detailPackage.description);
    const isVideo = Boolean(detailPackage.image_path?.match(/\.(mp4|webm)$/i));
    const mediaUrl =
      getImageUrl(detailPackage.image_path) || '/kleiora.grads-282.webp';

    return createPortal(
      <div
        className="fixed inset-0 z-[100] flex items-center justify-center bg-black/55 p-4 backdrop-blur-sm"
        onMouseDown={(event) => {
          if (event.target === event.currentTarget) {
            setDetailPackage(null);
          }
        }}
      >
        <div
          role="dialog"
          aria-modal="true"
          aria-labelledby="pricelist-detail-title"
          className="flex max-h-[88vh] w-full max-w-md flex-col overflow-hidden rounded-[28px] border border-[var(--line)] bg-[var(--surface)] text-[var(--text)] shadow-[0_30px_90px_rgba(0,0,0,.3)] sm:grid sm:max-h-[85vh] sm:max-w-2xl sm:grid-cols-[240px_1fr]"
        >
          {/* Desktop portrait media column */}
          <div className="relative hidden min-h-[360px] bg-[var(--surface2)] sm:block">
            {isVideo ? (
              <video
                src={mediaUrl}
                autoPlay
                loop
                muted
                playsInline
                className="absolute inset-0 h-full w-full object-cover"
              />
            ) : (
              <img
                src={mediaUrl}
                alt={detailPackage.name}
                className="absolute inset-0 h-full w-full object-cover"
              />
            )}
            {isOutOfTown && modalHasOutOfTownPrice && (
              <div className="absolute left-3 top-3 z-10">
                <span className="rounded-full bg-amber-500 px-2.5 py-1 text-[10px] font-bold text-white shadow-sm">
                  Luar Kota
                </span>
              </div>
            )}
          </div>

          {/* Content column */}
          <div className="flex max-h-[88vh] min-h-0 flex-col sm:max-h-[85vh]">
            {/* Modal header */}
            <div className="flex items-start justify-between gap-3 border-b border-[var(--line)] p-5 sm:p-6">
              <div className="flex min-w-0 items-start gap-3.5">
                {/* Mobile media thumbnail */}
                <div className="relative h-20 w-16 shrink-0 overflow-hidden rounded-xl bg-[var(--surface2)] sm:hidden">
                  {isVideo ? (
                    <video
                      src={mediaUrl}
                      autoPlay
                      loop
                      muted
                      playsInline
                      className="h-full w-full object-cover"
                    />
                  ) : (
                    <img
                      src={mediaUrl}
                      alt={detailPackage.name}
                      className="h-full w-full object-cover"
                    />
                  )}
                </div>

                <div className="min-w-0">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="text-[10px] font-bold uppercase tracking-[.18em] text-[var(--gold-dark)]">
                      Detail Keterangan Paket
                    </span>
                    {isOutOfTown && modalHasOutOfTownPrice && (
                      <span className="rounded-full bg-amber-500 px-2 py-0.5 text-[10px] font-bold text-white sm:hidden">
                        Luar Kota
                      </span>
                    )}
                  </div>

                  <h3
                    id="pricelist-detail-title"
                    className="mt-1 font-serif text-2xl font-semibold leading-tight text-[var(--text)] sm:text-3xl"
                  >
                    {detailPackage.name}
                  </h3>

                  <div className="mt-1.5 flex flex-wrap items-baseline gap-2">
                    <p className="text-base font-bold text-[var(--gold-dark)] sm:text-lg">
                      {formatRupiah(modalPrice)}
                    </p>
                    {isOutOfTown && modalHasOutOfTownPrice && (
                      <p className="text-xs text-[var(--muted)] line-through">
                        Makassar: {formatRupiah(detailPackage.price)}
                      </p>
                    )}
                  </div>
                </div>
              </div>

              <button
                type="button"
                onClick={() => setDetailPackage(null)}
                className="flex h-9 w-9 shrink-0 items-center justify-center rounded-full border border-[var(--line)] text-[var(--muted)] transition hover:bg-[var(--surface2)] hover:text-[var(--text)]"
                aria-label="Tutup detail paket"
              >
                <X className="h-4 w-4" />
              </button>
            </div>

            {/* Scrollable details */}
            <div className="flex-1 space-y-5 overflow-y-auto p-5 sm:p-6">
              {/* Highlights summary */}
              <div className="grid grid-cols-3 gap-2">
                <div className="rounded-2xl border border-[var(--line)] bg-[var(--surface2)] p-2.5 text-center">
                  <Clock className="mx-auto h-4 w-4 text-[var(--gold-dark)]" />
                  <p className="mt-1 text-[11px] font-semibold leading-tight text-[var(--text)]">
                    {durationText}
                  </p>
                </div>
                <div className="rounded-2xl border border-[var(--line)] bg-[var(--surface2)] p-2.5 text-center">
                  <MapPin className="mx-auto h-4 w-4 text-[var(--gold-dark)]" />
                  <p className="mt-1 text-[11px] font-semibold leading-tight text-[var(--text)]">
                    {locationText}
                  </p>
                </div>
                <div className="rounded-2xl border border-[var(--line)] bg-[var(--surface2)] p-2.5 text-center">
                  <Images className="mx-auto h-4 w-4 text-[var(--gold-dark)]" />
                  <p className="mt-1 text-[11px] font-semibold leading-tight text-[var(--text)]">
                    {outputText}
                  </p>
                </div>
              </div>

              {(detailPackage.includes_print || detailPackage.includes_teaser) && (
                <div className="flex flex-wrap gap-2">
                  {detailPackage.includes_print && (
                    <span className="inline-flex items-center gap-1.5 rounded-full border border-[var(--line)] bg-[var(--surface2)] px-3 py-1 text-xs font-medium text-[var(--text)]">
                      <Printer className="h-3.5 w-3.5 text-[var(--gold-dark)]" />
                      {detailPackage.includes_print}
                    </span>
                  )}
                  {detailPackage.includes_teaser && (
                    <span className="inline-flex items-center gap-1.5 rounded-full border border-[var(--line)] bg-[var(--surface2)] px-3 py-1 text-xs font-medium text-[var(--text)]">
                      <Film className="h-3.5 w-3.5 text-[var(--gold-dark)]" />
                      Termasuk Video Teaser
                    </span>
                  )}
                </div>
              )}

              {/* Full package description */}
              <div>
                <p className="text-[11px] font-bold uppercase tracking-[.15em] text-[var(--muted)]">
                  Keterangan Lengkap
                </p>

                <div className="mt-2.5 rounded-2xl border border-[var(--line)] bg-[var(--bg)] p-4">
                  {parsedDesc.intro && (
                    <p className="mb-2.5 text-sm font-semibold text-[var(--text)]">
                      {parsedDesc.intro}
                    </p>
                  )}

                  {parsedDesc.bullets.length > 0 && (
                    <ul className="space-y-2.5">
                      {parsedDesc.bullets.map((item, idx) => (
                        <li key={idx} className="flex items-start gap-2.5">
                          <CheckCircle2 className="mt-0.5 h-4 w-4 shrink-0 text-[var(--gold-dark)]" />
                          <span className="whitespace-pre-line text-sm leading-relaxed text-[var(--text)]">
                            {item}
                          </span>
                        </li>
                      ))}
                    </ul>
                  )}

                  {parsedDesc.paragraphs.length > 0 && (
                    <div
                      className={`${
                        parsedDesc.bullets.length > 0 ? 'mt-3 ' : ''
                      }space-y-2`}
                    >
                      {parsedDesc.paragraphs.map((paragraph, idx) => (
                        <p
                          key={idx}
                          className="whitespace-pre-line text-sm leading-relaxed text-[var(--text)]"
                        >
                          {paragraph}
                        </p>
                      ))}
                    </div>
                  )}

                  {!parsedDesc.intro &&
                    parsedDesc.bullets.length === 0 &&
                    parsedDesc.paragraphs.length === 0 && (
                      <p className="text-sm text-[var(--muted)]">
                        Hubungi admin untuk informasi tambahan mengenai paket ini.
                      </p>
                    )}
                </div>
              </div>

              {/* Package-specific promo explanation inside detail popup */}
              {(() => {
                const { hasDiscount, hasExtraPhotos } =
                  getPackagePromoState(detailPackage);
                if (!hasDiscount && !hasExtraPhotos) return null;

                if (hasDiscount) {
                  const discountedPrice = Math.max(
                    0,
                    modalPrice - (detailPackage.promo_discount || 0)
                  );
                  return (
                    <div className="rounded-2xl border border-emerald-200 bg-emerald-50 p-3.5 text-xs leading-relaxed text-emerald-900">
                      <div className="flex items-center gap-1.5 font-bold text-emerald-800">
                        <Sparkles className="h-3.5 w-3.5 shrink-0 text-emerald-600" />
                        <span>Promo Tersedia untuk Paket Ini</span>
                      </div>
                      <p className="mt-1">
                        Hemat{' '}
                        <strong>{formatRupiah(detailPackage.promo_discount)}</strong>{' '}
                        (jadi{' '}
                        <strong>{formatRupiah(discountedPrice)}</strong>){' '}
                        {earlyBirdOn && referralOn
                          ? `jika booking minimal H-${promoSettings?.early_bird_min_days || 14} (Early Bird) atau memakai Kode Referral teman.`
                          : earlyBirdOn
                          ? `jika booking minimal H-${promoSettings?.early_bird_min_days || 14} sebelum sesi (Early Bird).`
                          : 'dengan memasukkan Kode Referral teman saat mengisi form.'}
                      </p>
                      {referralOn && (detailPackage.referral_cashback || 0) > 0 && (
                        <p className="mt-1 text-[11px] text-emerald-800">
                          Teman yang mengajakmu juga dapat{' '}
                          <strong>
                            Cashback {formatRupiah(detailPackage.referral_cashback)}
                          </strong>{' '}
                          setelah pembayaranmu terverifikasi.
                        </p>
                      )}
                    </div>
                  );
                }

                return (
                  <div className="rounded-2xl border border-amber-200 bg-amber-50 p-3.5 text-xs leading-relaxed text-amber-900">
                    <div className="flex items-center gap-1.5 font-bold text-amber-900">
                      <Gift className="h-3.5 w-3.5 shrink-0 text-amber-700" />
                      <span>Bonus Referral untuk Paket Ini</span>
                    </div>
                    <p className="mt-1">
                      Gunakan <strong>Kode Referral teman</strong> saat mengisi form agar
                      kamu dan temanmu masing-masing otomatis mendapat bonus{' '}
                      <strong>
                        +{detailPackage.referral_extra_photos} extra foto edit
                      </strong>
                      !
                    </p>
                  </div>
                );
              })()}
            </div>

            {/* Footer actions */}
            <div className="border-t border-[var(--line)] bg-[var(--surface)] p-4 sm:px-6 sm:py-4">
              {onSelectPackage ? (
                <button
                  type="button"
                  onClick={() => {
                    const code = detailPackage.code;
                    setDetailPackage(null);
                    onSelectPackage(code);
                  }}
                  className="inline-flex w-full items-center justify-center gap-2 rounded-full bg-[var(--text)] px-5 py-2.5 text-xs font-bold text-[var(--surface)] transition hover:bg-[#34312d] active:scale-[0.98]"
                >
                  Pilih Paket <ArrowRight className="h-3.5 w-3.5" />
                </button>
              ) : (
                <Link
                  href={`/booking?package=${encodeURIComponent(detailPackage.code)}`}
                  onClick={() => setDetailPackage(null)}
                  className="inline-flex w-full items-center justify-center gap-2 rounded-full bg-[var(--text)] px-5 py-2.5 text-xs font-bold text-[var(--surface)] transition hover:bg-[#34312d] active:scale-[0.98]"
                >
                  Pilih Paket <ArrowRight className="h-3.5 w-3.5" />
                </Link>
              )}
            </div>
          </div>
        </div>
      </div>,
      document.body
    );
  };

  return (
    <div className="w-full">
      {(title || subtitle) && (
        <div className="mx-auto mb-10 max-w-xl text-center">
          {subtitle && (
            <p className="text-xs font-bold uppercase tracking-[.2em] text-[var(--gold-dark)]">
              {subtitle}
            </p>
          )}
          {title && (
            <h2 className="mt-2 font-serif text-3xl font-medium sm:text-4xl text-[var(--text)]">
              {title}
            </h2>
          )}
        </div>
      )}

      {/* Dynamic Promo Info Banner above pricelist cards */}
      {shouldRenderPromoBanner && (
        <div className="mb-6 overflow-hidden rounded-[22px] border border-[var(--gold)] bg-[var(--gold-glow)] p-4 sm:p-5">
          <div className="flex items-center justify-between gap-3">
            <div className="flex items-center gap-2.5 min-w-0">
              <div className="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-[var(--surface)] text-[var(--gold-dark)] shadow-sm">
                <Gift className="h-4 w-4" />
              </div>
              <div className="min-w-0">
                <p className="text-[10px] font-bold uppercase tracking-[.16em] text-[var(--gold-dark)]">
                  Promo Wisudawan Aktif
                </p>
                <h3 className="mt-0.5 font-serif text-xl sm:text-2xl font-semibold tracking-tight text-[var(--text)] leading-snug">
                  {maxDiscount > 0 ? (
                    <>
                      Hemat hingga {formatRupiah(maxDiscount)}
                      {maxExtraPhotos > 0 && (
                        <>
                          {' '}
                          <span className="italic font-normal">&amp;</span> Bonus +{maxExtraPhotos} Foto Edit
                        </>
                      )}
                    </>
                  ) : (
                    `Bonus Referral +${maxExtraPhotos} Extra Foto Edit`
                  )}
                </h3>
              </div>
            </div>
            <button
              type="button"
              onClick={() => setPromoOpen((v) => !v)}
              className="inline-flex shrink-0 items-center gap-1 rounded-full border border-[var(--gold)] bg-[var(--surface)] px-3 py-1.5 text-[11px] font-bold text-[var(--gold-dark)] transition hover:bg-[var(--gold-dark)] hover:text-white"
            >
              <span>{promoOpen ? 'Sembunyikan' : 'Cara Klaim'}</span>
              <ChevronDown
                className={`h-3.5 w-3.5 transition-transform duration-200 ${
                  promoOpen ? 'rotate-180' : ''
                }`}
              />
            </button>
          </div>

          {promoOpen && (
            <div className="mt-4 grid gap-2.5 sm:grid-cols-3">
              {hasVisibleEarlyBird && (
                <div className="rounded-2xl border border-[var(--line)] bg-[var(--surface)] p-3.5">
                  <div className="flex items-center gap-1.5 text-xs font-bold text-[var(--text)]">
                    <CalendarClock className="h-3.5 w-3.5 shrink-0 text-emerald-600" />
                    <span>Early Bird (Min. H-{promoSettings?.early_bird_min_days || 14})</span>
                  </div>
                  <p className="mt-1.5 text-[11px] leading-relaxed text-[var(--muted)]">
                    Booking minimal <strong>H-{promoSettings?.early_bird_min_days || 14}</strong>{' '}
                    sebelum tanggal sesi otomatis hemat{' '}
                    <strong className="text-emerald-700">
                      {minDiscount === maxDiscount
                        ? formatRupiah(maxDiscount)
                        : `${formatRupiah(minDiscount)} – ${formatRupiah(maxDiscount)}`}
                    </strong>{' '}
                    pada paket berlabel promo.
                  </p>
                </div>
              )}

              {hasVisibleReferral && (
                <div className="rounded-2xl border border-[var(--line)] bg-[var(--surface)] p-3.5">
                  <div className="flex items-center gap-1.5 text-xs font-bold text-[var(--text)]">
                    <Users className="h-3.5 w-3.5 shrink-0 text-[var(--gold-dark)]" />
                    <span>Bonus Referral Teman</span>
                  </div>
                  <p className="mt-1.5 text-[11px] leading-relaxed text-[var(--muted)]">
                    Pakai atau bagikan kode booking (maks.{' '}
                    <strong>{promoSettings?.max_referrals_per_booking || 3} teman</strong>):
                    {maxCashback > 0 && (
                      <>
                        {' '}
                        teman ambil paket berdiskon → pengajak dapat{' '}
                        <strong className="text-emerald-700">
                          Cashback s.d. {formatRupiah(maxCashback)}
                        </strong>
                        {maxExtraPhotos > 0 ? ';' : '.'}
                      </>
                    )}
                    {maxExtraPhotos > 0 && (
                      <>
                        {' '}
                        ambil paket bonus edit → keduanya dapat{' '}
                        <strong className="text-amber-800">
                          +{maxExtraPhotos} foto edit
                        </strong>
                        .
                      </>
                    )}
                  </p>
                </div>
              )}

              <div className="rounded-2xl border border-[var(--line)] bg-[var(--surface)] p-3.5">
                <div className="flex items-center gap-1.5 text-xs font-bold text-[var(--text)]">
                  <Sparkles className="h-3.5 w-3.5 shrink-0 text-[var(--gold-dark)]" />
                  <span>Cara Klaim Mudah</span>
                </div>
                <p className="mt-1.5 text-[11px] leading-relaxed text-[var(--muted)]">
                  {promoSettings?.require_social_follow ? (
                    <>
                      Cukup follow Instagram{' '}
                      <strong className="text-[var(--text)]">@{igHandle}</strong>
                      {ttHandle && ttHandle !== igHandle ? (
                        <>
                          {' '}
                          atau TikTok{' '}
                          <strong className="text-[var(--text)]">@{ttHandle}</strong>
                        </>
                      ) : (
                        ' atau TikTok resmi kami'
                      )}
                      , lalu pilih tanggal sesi / masukkan kode teman di halaman Form Data.
                    </>
                  ) : (
                    'Pilih paket berlabel promo, lalu tentukan tanggal sesi atau masukkan kode referral teman di halaman Form Data.'
                  )}
                </p>
              </div>
            </div>
          )}
        </div>
      )}

      {/* Grid layout matching reference screenshot: 2 columns on mobile/tablet */}
      <div className="grid gap-4 grid-cols-2 sm:grid-cols-2 md:grid-cols-3 lg:grid-cols-4">
        {visiblePackages.map((pkg) => {
          const isSelected = selectedCode === pkg.code;
          const displayPrice = effectivePrice(pkg, region);
          const hasOutOfTownPrice = pkg.price_out_of_town > 0;
          const { durationText, locationText, outputText } =
            getPackageHighlights(pkg);
          const { hasDiscount, hasExtraPhotos } = getPackagePromoState(pkg);

          return (
            <div
              key={pkg.code || pkg.id}
              className={`group relative flex flex-col justify-between overflow-hidden rounded-[24px] border bg-[var(--surface)] p-3 sm:p-4 transition-all duration-300 hover:-translate-y-1 hover:shadow-lg ${
                isSelected
                  ? 'border-[var(--gold)] ring-2 ring-[var(--gold)]/30 shadow-md'
                  : 'border-[var(--line)]'
              }`}
            >
              {/* Out-of-town badge */}
              {isOutOfTown && hasOutOfTownPrice && (
                <div className="absolute left-2.5 top-2.5 z-10">
                  <span className="rounded-full bg-amber-500 px-2 py-0.5 text-[10px] font-bold text-white shadow-sm">
                    Luar Kota
                  </span>
                </div>
              )}

              {/* Media preview with 3:4 aspect ratio matching reference */}
              <div
                onClick={() => setDetailPackage(pkg)}
                className="relative aspect-[3/4] w-full cursor-pointer overflow-hidden rounded-[18px] bg-[var(--surface2)] shadow-inner"
              >
                {pkg.image_path?.match(/\.(mp4|webm)$/i) ? (
                  <video
                    src={getImageUrl(pkg.image_path)}
                    autoPlay
                    loop
                    muted
                    playsInline
                    className="absolute inset-0 h-full w-full object-cover transition-transform duration-500 group-hover:scale-105"
                  />
                ) : (
                  <img
                    src={getImageUrl(pkg.image_path) || '/kleiora.grads-282.webp'}
                    alt={pkg.name}
                    className="absolute inset-0 h-full w-full object-cover transition-transform duration-500 group-hover:scale-105"
                  />
                )}
              </div>

              {/* Card content */}
              <div className="mt-3 flex flex-1 flex-col justify-between">
                <div>
                  <h3 className="font-serif text-base sm:text-xl font-semibold text-[var(--text)] line-clamp-1">
                    {pkg.name}
                  </h3>

                  <div className="mt-0.5">
                    <p className="text-xs sm:text-sm font-bold text-[var(--gold-dark)]">
                      {formatRupiah(displayPrice)}
                    </p>
                    {/* Show original Makassar price as reference when out of town */}
                    {isOutOfTown && hasOutOfTownPrice && (
                      <p className="text-[10px] text-[var(--muted)] line-through">
                        Makassar: {formatRupiah(pkg.price)}
                      </p>
                    )}

                    {/* Promo badge per package */}
                    <div className="mt-1.5 flex flex-wrap gap-1">
                      {hasDiscount && (
                        <span className="inline-flex items-center gap-1 rounded-full border border-emerald-200 bg-emerald-50 px-2 py-0.5 text-[10px] font-bold text-emerald-700">
                          <Sparkles className="h-2.5 w-2.5 shrink-0" />
                          <span>
                            Hemat s.d.{' '}
                            {formatRupiah(
                              (pkg.promo_discount || 0) +
                                (referralOn
                                  ? (pkg.referral_cashback || 0) * (promoSettings?.max_referrals_per_booking || 3)
                                  : 0)
                            )}
                          </span>
                        </span>
                      )}
                      {!hasDiscount && hasExtraPhotos && (
                        <span className="inline-flex items-center gap-1 rounded-full border border-amber-200 bg-amber-50 px-2 py-0.5 text-[10px] font-bold text-amber-800">
                          <Gift className="h-2.5 w-2.5 shrink-0" />
                          <span>
                            Referral s.d. +
                            {(pkg.referral_extra_photos || 0) * (promoSettings?.max_referrals_per_booking || 3)} foto edit
                          </span>
                        </span>
                      )}
                    </div>
                  </div>

                  {/* Highlights list */}
                  <div className="mt-3 grid gap-1 text-[11px] text-[var(--muted)]">
                    <div className="flex items-center gap-1.5">
                      <Clock className="h-3 w-3 shrink-0 text-[var(--gold)]" />
                      <span className="truncate">{durationText}</span>
                    </div>
                    <div className="flex items-center gap-1.5">
                      <MapPin className="h-3 w-3 shrink-0 text-[var(--gold)]" />
                      <span className="truncate">{locationText}</span>
                    </div>
                    <div className="flex items-center gap-1.5">
                      <Images className="h-3 w-3 shrink-0 text-[var(--gold)]" />
                      <span className="truncate">{outputText}</span>
                    </div>
                  </div>
                </div>

                <div className="mt-4 flex flex-col gap-2">
                  <button
                    type="button"
                    onClick={() => setDetailPackage(pkg)}
                    className="inline-flex w-full items-center justify-center gap-1.5 rounded-full border border-[var(--gold)] bg-[var(--gold-glow)] px-3 py-2 text-[11px] sm:text-xs font-bold text-[var(--gold-dark)] transition hover:border-[var(--gold-dark)] hover:bg-[var(--gold-dark)] hover:text-white active:scale-[0.98]"
                  >
                    <Eye className="h-3.5 w-3.5 shrink-0" />
                    <span className="sm:hidden">Lihat Detail</span>
                    <span className="hidden sm:inline">Lihat Detail Keterangan</span>
                  </button>

                  {onSelectPackage ? (
                    <button
                      type="button"
                      onClick={() => onSelectPackage(pkg.code)}
                      className="inline-flex w-full items-center justify-center gap-2 rounded-full bg-[var(--text)] text-[var(--surface)] hover:bg-[#34312d] py-2.5 px-4 text-xs font-bold transition active:scale-[0.98]"
                    >
                      Pilih Paket <ArrowRight className="h-3.5 w-3.5" />
                    </button>
                  ) : (
                    <Link
                      href={`/booking?package=${encodeURIComponent(pkg.code)}`}
                      className="inline-flex w-full items-center justify-center gap-2 rounded-full bg-[var(--text)] text-[var(--surface)] hover:bg-[#34312d] py-2.5 px-4 text-xs font-bold transition active:scale-[0.98]"
                    >
                      Pilih Paket <ArrowRight className="h-3.5 w-3.5" />
                    </Link>
                  )}
                </div>
              </div>
            </div>
          );
        })}
      </div>

      {/* Button "Lihat Semua Pricelist" when packages count > 4 */}
      {packages.length > 4 && (
        <div className="mt-8 text-center">
          <button
            type="button"
            onClick={() => setShowAll(!showAll)}
            className="inline-flex w-full sm:w-auto items-center justify-center gap-2.5 rounded-full border border-[var(--gold-dark)] bg-[var(--surface)] px-8 py-4 text-xs font-bold uppercase tracking-wider text-[var(--gold-dark)] shadow-sm transition hover:bg-[var(--gold-dark)] hover:text-white active:scale-[0.98]"
          >
            {!showAll
              ? `LIHAT SEMUA PRICELIST (${packages.length} PAKET)`
              : 'SEMBUNYIKAN PRICELIST'}
            <ChevronDown
              className={`h-4 w-4 transition-transform duration-300 ${
                showAll ? 'rotate-180' : ''
              }`}
            />
          </button>
        </div>
      )}

      {renderDetailModal()}
    </div>
  );
}

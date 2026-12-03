'use client';

import Link from 'next/link';
import { useRouter, useSearchParams } from 'next/navigation';
import { FormEvent, Suspense, useEffect, useMemo, useState } from 'react';
import { ArrowLeft, Check, CheckCircle2, Clock, Loader2, Upload, MapPin, Calendar, Landmark, QrCode, Wallet, ImageIcon, Copy, Download, AlertCircle, X, Gift, Sparkles, Share2, ExternalLink } from 'lucide-react';
import { SiteFooter, SiteHeader } from '@/components/site-header';
import { apiRequest, BookingItem, formatRupiah, PackageItem, PromoSettings, ReferralValidationResult, getImageUrl, API_BASE_URL } from '@/lib/api';
import { LocationAutocomplete } from '@/components/LocationAutocomplete';
import { CampusAutocomplete } from '@/components/CampusAutocomplete';
import { PricelistGallery } from '@/components/PricelistGallery';
import { RegionSwitcher } from '@/components/RegionSwitcher';
import { ConfirmDialog } from '@/components/ConfirmDialog';
import { useRegion, effectivePrice } from '@/lib/useRegion';
import imageCompression from 'browser-image-compression';

interface Slot { hour: string; remaining: number; available: boolean }

function todayInMakassar() {
  const parts = new Intl.DateTimeFormat('en', { timeZone: 'Asia/Makassar', year: 'numeric', month: '2-digit', day: '2-digit' }).formatToParts(new Date());
  const value = Object.fromEntries(parts.map(part => [part.type, part.value]));
  return `${value.year}-${value.month}-${value.day}`;
}

function cleanWhatsAppNumber(input: string): { cleaned: string; hadSymbols: boolean } {
  const trimmed = input.trim();
  const hadSymbols = /[-+() .]/.test(trimmed);
  let cleaned = trimmed;
  if (cleaned.startsWith('+62')) {
    cleaned = '0' + cleaned.slice(3);
  } else if (cleaned.startsWith('62')) {
    cleaned = '0' + cleaned.slice(2);
  } else if (cleaned.startsWith('+')) {
    cleaned = cleaned.slice(1);
  }
  cleaned = cleaned.replace(/\D/g, '');
  return { cleaned, hadSymbols };
}

const MAX_DRAFT_AGE_MS = 24 * 60 * 60 * 1000; // Batas draft 24 jam

const DEFAULT_PROMO_SETTINGS: PromoSettings = {
  early_bird_enabled: true,
  early_bird_min_days: 14,
  referral_enabled: true,
  max_referrals_per_booking: 3,
  require_social_follow: true,
  instagram_username: 'kleiora.grads',
  tiktok_username: 'kleiora.grads',
};

function daysBetweenDates(fromYMD: string, toYMD: string): number {
  if (!fromYMD || !toYMD) return 0;
  const from = Date.parse(`${fromYMD}T00:00:00Z`);
  const to = Date.parse(`${toYMD}T00:00:00Z`);
  if (Number.isNaN(from) || Number.isNaN(to)) return 0;
  return Math.floor((to - from) / (24 * 60 * 60 * 1000));
}

function BookingFlow() {
  const router = useRouter();
  const searchParams = useSearchParams();
  const { region, setRegion, detecting } = useRegion();
  const [packages, setPackages] = useState<PackageItem[]>([]);
  const [promoSettings, setPromoSettings] = useState<PromoSettings>(DEFAULT_PROMO_SETTINGS);
  const [selectedCode, setSelectedCode] = useState(searchParams.get('package') ?? '');
  const [step, setStep] = useState(1);
  const [loading, setLoading] = useState(true);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState('');
  const [booking, setBooking] = useState<BookingItem | null>(null);
  const [bookingAccessToken, setBookingAccessToken] = useState('');
  const [slots, setSlots] = useState<Slot[]>([]);
  const [slotsLoading, setSlotsLoading] = useState(false);
  
  // Manual Payment states
  const [proof, setProof] = useState<File | null>(null);
  const [proofPreview, setProofPreview] = useState('');
  const [processingProof, setProcessingProof] = useState(false);
  const [paymentMethod, setPaymentMethod] = useState('qris');
  const [copiedText, setCopiedText] = useState('');
  const [dpRawInput, setDpRawInput] = useState('');
  const [dpCustomError, setDpCustomError] = useState('');
  const [paymentMethodError, setPaymentMethodError] = useState('');
  const [proofError, setProofError] = useState('');
  const [phoneNotice, setPhoneNotice] = useState('');
  
  // QRIS Midtrans states
  const [requestID, setRequestID] = useState('');
  const [qrAvailable, setQRAvailable] = useState(false);
  const [qrImage, setQRImage] = useState('');
  const [timeLeft, setTimeLeft] = useState(30 * 60);
  const [showNewBooking, setShowNewBooking] = useState(false);

  const [form, setForm] = useState({
    full_name: '',
    campus_name: '',
    whatsapp: '',
    social_platform: 'instagram' as 'instagram' | 'tiktok',
    social_username: '',
    social_followed: false,
    referral_code: searchParams.get('ref')?.toUpperCase() ?? '',
    session_date: '',
    session_hour: '',
    session_location: '',
    payment_type: 'full',
    notes: '',
    custom_dp_amount: 0,
  });
  const [referralChecking, setReferralChecking] = useState(false);
  const [referralInfo, setReferralInfo] = useState<ReferralValidationResult | null>(null);
  const [referralError, setReferralError] = useState('');
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({});
  const [mounted, setMounted] = useState(false);
  const bookingCode = booking?.code;
  const bookingDetails = booking ?? form;

  useEffect(() => {
    if (!proof) {
      setProofPreview('');
      return;
    }
    const previewURL = URL.createObjectURL(proof);
    setProofPreview(previewURL);
    return () => URL.revokeObjectURL(previewURL);
  }, [proof]);

  useEffect(() => {
    return () => { if (qrImage) URL.revokeObjectURL(qrImage); };
  }, [qrImage]);

  async function copyToClipboard(text: string) {
    try {
      await navigator.clipboard.writeText(text);
      setCopiedText(text);
      setTimeout(() => setCopiedText(''), 2000);
    } catch (err) {
      console.error('Gagal menyalin:', err);
    }
  }

  // Restore state on mount (dengan batas kedaluwarsa 24 jam)
  useEffect(() => {
    const freshID = Array.from(crypto.getRandomValues(new Uint8Array(32)), v => v.toString(16).padStart(2, '0')).join('');
    setRequestID(freshID);
    try {
      const rawSaved = localStorage.getItem('kleiora_booking_state');
      if (rawSaved) {
        const saved = JSON.parse(rawSaved);
        const savedAt = Number(saved?.savedAt || 0);
        const isExpired = !savedAt || (Date.now() - savedAt > MAX_DRAFT_AGE_MS);

        // Jika draft sudah lewat 24 jam atau data usang tanpa timestamp:
        if (isExpired) {
          localStorage.removeItem('kleiora_booking_state');
          router.replace('/');
          return;
        }

        // Jika tanggal sesi yang tersimpan sudah berlalu di masa lalu:
        if (saved?.form?.session_date && saved.form.session_date < todayInMakassar()) {
          localStorage.removeItem('kleiora_booking_state');
          router.replace('/');
          return;
        }

        if (saved?.booking && saved?.bookingAccessToken) {
          // Jika waktu pembayaran booking sudah kedaluwarsa:
          if (saved.booking.payment_expires_at && Date.parse(saved.booking.payment_expires_at) < Date.now()) {
            localStorage.removeItem('kleiora_booking_state');
            router.replace('/');
            return;
          }
          setBooking(saved.booking);
          setBookingAccessToken(saved.bookingAccessToken);
          setSelectedCode(saved.booking.package.code);
          if (saved.booking.payment_method) setPaymentMethod(saved.booking.payment_method);
          setStep(3);
          if (saved.requestID) setRequestID(saved.requestID);
        } else if (saved?.form) {
          const urlRef = searchParams.get('ref')?.toUpperCase() ?? '';
          setForm(prev => ({
            ...prev,
            ...saved.form,
            social_platform: saved.form.social_platform || 'instagram',
            social_username: saved.form.social_username || '',
            social_followed: Boolean(saved.form.social_followed),
            referral_code: urlRef || saved.form.referral_code || '',
          }));
          if (saved.form.custom_dp_amount) {
            setDpRawInput(saved.form.custom_dp_amount.toLocaleString('id-ID'));
          }
          setSelectedCode(searchParams.get('package') || saved.selectedCode || '');
          if (saved.paymentMethod) setPaymentMethod(saved.paymentMethod);
          if (saved.requestID) setRequestID(saved.requestID);
        }
      }
    } catch {
      localStorage.removeItem('kleiora_booking_state');
    }

    const recovery = new URLSearchParams(window.location.hash.slice(1));
    const code = recovery.get('code'), token = recovery.get('token');
    if (code && token) {
      window.history.replaceState(null, '', window.location.pathname + window.location.search);
      apiRequest<BookingItem>(`/bookings/${encodeURIComponent(code)}`, { headers: { 'X-Booking-Token': token } })
        .then(existing => {
          setBooking(existing);
          setBookingAccessToken(token);
          setSelectedCode(existing.package.code);
          if (existing.payment_method) setPaymentMethod(existing.payment_method);
          setStep(3);
        })
        .catch(err => setError(err.message));
    }
    setMounted(true);
  }, [router]);

  // Pantau kedaluwarsa saat tab di handphone aktif kembali dari background
  useEffect(() => {
    function checkExpiry() {
      try {
        const rawSaved = localStorage.getItem('kleiora_booking_state');
        if (rawSaved) {
          const saved = JSON.parse(rawSaved);
          const savedAt = Number(saved?.savedAt || 0);
          if (!savedAt || Date.now() - savedAt > MAX_DRAFT_AGE_MS) {
            localStorage.removeItem('kleiora_booking_state');
            router.replace('/');
          }
        }
      } catch {
        localStorage.removeItem('kleiora_booking_state');
      }
    }

    window.addEventListener('focus', checkExpiry);
    document.addEventListener('visibilitychange', checkExpiry);
    return () => {
      window.removeEventListener('focus', checkExpiry);
      document.removeEventListener('visibilitychange', checkExpiry);
    };
  }, [router]);

  // Save state on change (dengan timestamp savedAt)
  useEffect(() => {
    if (!mounted) return;
    if (step < 4) {
      localStorage.setItem('kleiora_booking_state', JSON.stringify({
        step, selectedCode, form, paymentMethod, booking, bookingAccessToken, requestID, savedAt: Date.now()
      }));
    } else {
      localStorage.removeItem('kleiora_booking_state');
    }
  }, [step, selectedCode, form, paymentMethod, booking, bookingAccessToken, requestID, mounted]);

  // Timer for QRIS / payment expiration
  useEffect(() => {
    if (!booking?.payment_expires_at || step === 4) return;
    const tick = () => setTimeLeft(Math.max(0, Math.ceil((Date.parse(booking.payment_expires_at!) - Date.now()) / 1000)));
    tick();
    const timer = setInterval(tick, 1000);
    return () => clearInterval(timer);
  }, [booking?.payment_expires_at, step]);

  // Recover saved bookings and track both manual review and QRIS payments.
  useEffect(() => {
    if (!mounted || !bookingCode || !bookingAccessToken || (step !== 3 && !(step === 4 && booking?.payment_status === 'submitted'))) return;
    let stopped = false, timer: ReturnType<typeof setTimeout>;
    async function poll() {
      try {
        const headers = { 'X-Booking-Token': bookingAccessToken };
        const result = paymentMethod === 'qris'
          ? await apiRequest<{ booking: BookingItem; qr_available: boolean }>(`/bookings/${bookingCode}/payment`, { headers })
          : { booking: await apiRequest<BookingItem>(`/bookings/${bookingCode}`, { headers }), qr_available: false };
        if (stopped) return;
        setBooking(result.booking);
        setQRAvailable(result.qr_available);
        if (['submitted', 'verified', 'payment_review', 'refunded'].includes(result.booking.payment_status)) {
          setStep(4);
          if (result.booking.payment_status !== 'submitted') return;
        }
      } catch (err) {
        if (!stopped) setError(err instanceof Error ? err.message : 'Status pembayaran belum dapat diperiksa.');
      }
      if (!stopped) timer = setTimeout(poll, 10000);
    }
    poll();
    return () => { stopped = true; clearTimeout(timer); };
  }, [mounted, bookingCode, bookingAccessToken, step, paymentMethod, booking?.payment_status]);

  // Load QRIS PNG image
  useEffect(() => {
    if (!bookingCode || !bookingAccessToken || !qrAvailable || paymentMethod !== 'qris') {
      setQRImage('');
      return;
    }
    const controller = new AbortController();
    let blobURL = '';
    fetch(`${API_BASE_URL}/bookings/${bookingCode}/qris.png`, { headers: { 'X-Booking-Token': bookingAccessToken }, signal: controller.signal })
      .then(async response => {
        if (!response.ok) throw new Error('Gambar QRIS belum dapat dimuat. Klik tombol periksa untuk mencoba lagi.');
        return response.blob();
      })
      .then(blob => {
        if (!controller.signal.aborted) {
          blobURL = URL.createObjectURL(blob);
          setQRImage(blobURL);
        }
      })
      .catch(err => {
        if (!controller.signal.aborted) setError(err.message);
      });
    return () => { controller.abort(); if (blobURL) URL.revokeObjectURL(blobURL); };
  }, [bookingCode, bookingAccessToken, qrAvailable, paymentMethod]);

  const displayMinutes = Math.floor(timeLeft / 60).toString().padStart(2, '0');
  const displaySeconds = (timeLeft % 60).toString().padStart(2, '0');

  function updateField<K extends keyof typeof form>(field: K, value: (typeof form)[K]) {
    setForm(current => ({ ...current, [field]: value }));
    setFieldErrors(current => {
      if (!current[field as string]) return current;
      const next = { ...current };
      delete next[field as string];
      return next;
    });
  }

  async function verifyReferralCode(codeInput?: string, silentIfEmpty = true) {
    const code = (codeInput ?? form.referral_code).trim().toUpperCase();
    if (!code) {
      setReferralInfo(null);
      if (!silentIfEmpty) setReferralError('Masukkan kode referral teman terlebih dahulu.');
      else setReferralError('');
      return null;
    }
    setReferralChecking(true);
    setReferralError('');
    try {
      const qs = new URLSearchParams({ code });
      if (form.whatsapp.trim()) qs.set('whatsapp', form.whatsapp.trim());
      const res = await apiRequest<ReferralValidationResult>(`/referrals/validate?${qs.toString()}`);
      setReferralInfo(res);
      setForm(curr => ({ ...curr, referral_code: res.code }));
      return res;
    } catch (err) {
      setReferralInfo(null);
      const msg = err instanceof Error ? err.message : 'Kode referral tidak valid.';
      setReferralError(msg);
      return null;
    } finally {
      setReferralChecking(false);
    }
  }

  function validateForm() {
    const errors: Record<string, string> = {};
    if (form.full_name.trim().length < 3) errors.full_name = 'Masukkan nama lengkap minimal 3 karakter.';
    if (form.campus_name.trim().length < 2) errors.campus_name = 'Masukkan nama kampus.';
    if (!/^[0-9+][0-9 -]{7,19}$/.test(form.whatsapp.trim())) errors.whatsapp = 'Gunakan nomor WhatsApp yang valid, misalnya 081234567890.';
    if (promoSettings.require_social_follow || form.social_username.trim() !== '' || form.referral_code.trim() !== '') {
      const cleanedHandle = form.social_username.trim().replace(/^@+/, '').trim();
      if (cleanedHandle.length < 2) {
        errors.social_username = 'Masukkan username Instagram atau TikTok Anda (minimal 2 karakter).';
      } else if (!form.social_followed) {
        errors.social_username = 'Centang konfirmasi bahwa Anda sudah mem-follow akun resmi kami.';
      }
    }
    if (!form.session_date) errors.session_date = 'Pilih tanggal sesi.';
    if (!form.session_hour) errors.session_hour = 'Pilih jam sesi yang tersedia.';
    if (form.session_location.trim().length < 3) errors.session_location = 'Masukkan lokasi sesi.';
    return errors;
  }

  useEffect(() => {
    Promise.all([
      apiRequest<{ packages: PackageItem[] }>('/packages'),
      apiRequest<PromoSettings>('/promo-settings').catch(() => DEFAULT_PROMO_SETTINGS),
    ])
      .then(([data, settings]) => {
        const pkgs = [...data.packages];
        setPackages(pkgs);
        setPromoSettings(settings);
        if (!selectedCode && pkgs[0]) setSelectedCode(pkgs[0].code);
      })
      .catch(err => setError(err.message))
      .finally(() => setLoading(false));
  }, []); // eslint-disable-line react-hooks/exhaustive-deps

  // Auto-validate referral code when prefilled from URL (?ref=...)
  useEffect(() => {
    if (mounted && form.referral_code.trim() && !referralInfo && !referralChecking && !booking) {
      verifyReferralCode(form.referral_code, true);
    }
  }, [mounted]); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    if (!form.session_date) { setSlots([]); return; }
    setSlotsLoading(true);
    if (!booking) setForm(current => ({ ...current, session_hour: '' }));
    apiRequest<{ slots: Slot[] }>(`/availability?date=${form.session_date}`)
      .then(data => setSlots(data.slots))
      .catch(err => setError(err.message))
      .finally(() => setSlotsLoading(false));
  }, [form.session_date, booking]);

  const selectedPackage = useMemo(() => packages.find(pkg => pkg.code === selectedCode), [packages, selectedCode]);
  const isOutOfTown = region === 'out_of_town';
  // Effective base package price based on region (before promo discount)
  const basePackageAmount = useMemo(() => {
    if (!selectedPackage) return 0;
    return effectivePrice(selectedPackage, region);
  }, [selectedPackage, region]);

  const daysUntilSession = useMemo(() => {
    if (!form.session_date) return 0;
    return daysBetweenDates(todayInMakassar(), form.session_date);
  }, [form.session_date]);

  const isEarlyBirdEligible = useMemo(() => {
    if (!selectedPackage || !selectedPackage.promo_enabled || !promoSettings.early_bird_enabled) return false;
    return (selectedPackage.promo_discount || 0) > 0 && daysUntilSession >= promoSettings.early_bird_min_days;
  }, [selectedPackage, promoSettings.early_bird_enabled, promoSettings.early_bird_min_days, daysUntilSession]);

  const isReferralValid = Boolean(referralInfo?.valid && referralInfo.code === form.referral_code.trim().toUpperCase());

  const activePromoDiscount = useMemo(() => {
    if (booking) return booking.discount_amount || 0;
    if (!selectedPackage || !selectedPackage.promo_enabled) return 0;
    const pkgDiscount = selectedPackage.promo_discount || 0;
    if (pkgDiscount <= 0 || pkgDiscount >= basePackageAmount) return 0;
    if (isEarlyBirdEligible || isReferralValid) return pkgDiscount;
    return 0;
  }, [booking, selectedPackage, basePackageAmount, isEarlyBirdEligible, isReferralValid]);

  const activeBonusPhotos = useMemo(() => {
    if (booking) return booking.bonus_edited_photos || 0;
    if (!selectedPackage || !selectedPackage.promo_enabled) return 0;
    if (isReferralValid && (selectedPackage.promo_discount || 0) <= 0 && (selectedPackage.referral_extra_photos || 0) > 0) {
      return selectedPackage.referral_extra_photos || 0;
    }
    return 0;
  }, [booking, selectedPackage, isReferralValid]);

  const displayAmount = useMemo(() => {
    if (booking && booking.base_package_price) {
      return Math.max(0, booking.base_package_price - (booking.discount_amount || 0));
    }
    return Math.max(0, basePackageAmount - activePromoDiscount);
  }, [booking, basePackageAmount, activePromoDiscount]);

  async function proceedToPayment(event: FormEvent) {
    event.preventDefault();
    setError('');
    const validationErrors = validateForm();
    if (Object.keys(validationErrors).length > 0) {
      setFieldErrors(validationErrors);
      setError('Periksa kembali data yang ditandai di bawah ini.');
      const firstKey = Object.keys(validationErrors)[0];
      const targetElement = document.querySelector(`[data-field="${firstKey}"], [aria-invalid="true"]`);
      if (targetElement) {
        targetElement.scrollIntoView({ behavior: 'smooth', block: 'center' });
        (targetElement as HTMLElement)?.focus?.();
      }
      return;
    }
    if (form.referral_code.trim() !== '' && !isReferralValid) {
      const checked = await verifyReferralCode(form.referral_code, false);
      if (!checked) {
        setError('Kode referral tidak valid. Hapus kode atau gunakan kode yang aktif.');
        const el = document.querySelector('[data-field="referral_code"]');
        el?.scrollIntoView({ behavior: 'smooth', block: 'center' });
        return;
      }
    }
    if (form.payment_type === 'dp_custom' && (!form.custom_dp_amount || form.custom_dp_amount < 50000 || form.custom_dp_amount > displayAmount)) {
      const msg = 'Masukkan nominal DP Custom minimal Rp50.000 dan tidak lebih dari harga paket.';
      setDpCustomError(msg);
      setError(msg);
      return;
    }
    setFieldErrors({});
    setStep(3);
    window.scrollTo({ top: 0, behavior: 'smooth' });
  }

  async function createBooking() {
    if (!booking && form.payment_type === 'dp_custom' && (!Number.isInteger(form.custom_dp_amount) || form.custom_dp_amount < 50000 || form.custom_dp_amount > displayAmount)) {
      const msg = 'DP custom minimal Rp50.000 dan tidak boleh melebihi harga paket.';
      setDpCustomError(msg);
      setError(msg);
      const el = document.querySelector('[data-field="custom_dp_amount"]');
      el?.scrollIntoView({ behavior: 'smooth', block: 'center' });
      (el as HTMLElement)?.focus?.();
      return;
    }
    if (!paymentMethod) {
      const msg = 'Pilih metode pembayaran terlebih dahulu.';
      setPaymentMethodError(msg);
      setError(msg);
      const el = document.querySelector('[data-field="payment_methods"]');
      el?.scrollIntoView({ behavior: 'smooth', block: 'center' });
      return;
    }

    if (paymentMethod === 'qris') {
      setError(''); setSubmitting(true);
      try {
        let current = booking, token = bookingAccessToken;
        if (!current || !token) {
          const created = await apiRequest<{ booking: BookingItem; access_token: string }>('/bookings', {
            method: 'POST', body: JSON.stringify({ ...form, payment_method: 'qris', package_code: selectedCode, request_id: requestID, is_out_of_town: isOutOfTown }),
          });
          current = created.booking; token = created.access_token;
          setBooking(current); setBookingAccessToken(token);
        }
        const result = await apiRequest<{ booking: BookingItem; qr_available: boolean }>(`/bookings/${current.code}/qris`, {
          method: 'POST', headers: { 'X-Booking-Token': token },
        });
        setBooking(result.booking); setQRAvailable(result.qr_available);
        if (['verified', 'payment_review'].includes(result.booking.payment_status)) setStep(4);
      } catch (err) {
        setError(err instanceof Error ? err.message : 'QRIS belum dapat dibuat. Coba lagi.');
      } finally {
        setSubmitting(false);
      }
    } else {
      // Manual payment (transfer or ewallet)
      if (booking && !proof) {
        const msg = 'Silakan upload bukti pembayaran terlebih dahulu.';
        setProofError(msg);
        setError(msg);
        const el = document.querySelector('[data-field="proof_upload"]');
        el?.scrollIntoView({ behavior: 'smooth', block: 'center' });
        return;
      }
      if (proof && proof.size > 5 * 1024 * 1024) {
        const msg = 'Ukuran file bukti pembayaran terlalu besar (maksimal 5MB).';
        setProofError(msg);
        setError(msg);
        const el = document.querySelector('[data-field="proof_upload"]');
        el?.scrollIntoView({ behavior: 'smooth', block: 'center' });
        return;
      }
      setError(''); setSubmitting(true);
      try {
        let activeBooking = booking;
        let activeAccessToken = bookingAccessToken;
        if (!activeBooking || !activeAccessToken) {
          const result = await apiRequest<{ booking: BookingItem; access_token: string }>('/bookings', {
            method: 'POST', body: JSON.stringify({ ...form, payment_method: paymentMethod, package_code: selectedCode, request_id: requestID, is_out_of_town: isOutOfTown })
          });
          activeBooking = result.booking;
          activeAccessToken = result.access_token;
          setBooking(activeBooking);
          setBookingAccessToken(activeAccessToken);
          if (['submitted', 'verified'].includes(activeBooking.payment_status)) setStep(4);
          return;
        }
        if (proof) {
          const body = new FormData();
          body.append('proof', proof);
          body.append('payment_method', paymentMethod);
          await apiRequest(`/bookings/${activeBooking.code}/payment-proof`, {
            method: 'POST', headers: { 'X-Booking-Token': activeAccessToken }, body
          });
          setBooking({ ...activeBooking, payment_status: 'submitted' });
          setProof(null);
        }
        setStep(4);
        window.scrollTo({ top: 0, behavior: 'smooth' });
      } catch (err) {
        setError(err instanceof Error ? err.message : 'Booking gagal dibuat.');
      } finally {
        setSubmitting(false);
      }
    }
  }

  async function checkPayment() {
    if (!booking) return;
    setSubmitting(true); setError('');
    try {
      const result = await apiRequest<{ booking: BookingItem; qr_available: boolean }>(`/bookings/${booking.code}/payment`, { headers: { 'X-Booking-Token': bookingAccessToken } });
      setBooking(result.booking); setQRAvailable(result.qr_available);
      if (['verified', 'payment_review', 'refunded'].includes(result.booking.payment_status)) setStep(4);
      if (result.qr_available && !qrImage) {
        const response = await fetch(`${API_BASE_URL}/bookings/${booking.code}/qris.png`, { headers: { 'X-Booking-Token': bookingAccessToken } });
        if (!response.ok) throw new Error('Gambar QRIS belum tersedia.');
        setQRImage(URL.createObjectURL(await response.blob()));
      }
    } catch (err) { setError(err instanceof Error ? err.message : 'Status belum dapat diperiksa.'); }
    finally { setSubmitting(false); }
  }

  function startNewBooking() {
    setShowNewBooking(false);
    setBooking(null); setBookingAccessToken(''); setQRAvailable(false); setProof(null); setProofPreview('');
    setRequestID(Array.from(crypto.getRandomValues(new Uint8Array(32)), value => value.toString(16).padStart(2, '0')).join(''));
    setStep(1); setError('');
  }

  useEffect(() => {
    if (!error) return;
    const timer = setTimeout(() => setError(''), 6000);
    return () => clearTimeout(timer);
  }, [error]);

  return (
    <div className="min-h-screen bg-[var(--bg)]">
      <SiteHeader />
      <main className="mx-auto min-h-[85vh] max-w-6xl px-6 pb-24 pt-32">
        {/* Floating Toast Notification */}
        {error && (
          <div
            role="alert"
            className="fixed top-24 left-1/2 -translate-x-1/2 z-50 flex w-[92%] max-w-md items-center justify-between gap-3 rounded-2xl border border-red-200 bg-white/95 p-4 text-xs sm:text-sm text-red-900 shadow-2xl backdrop-blur-md border-l-4 border-l-red-500 animate-in fade-in slide-in-from-top-4"
          >
            <div className="flex items-center gap-3">
              <AlertCircle className="h-5 w-5 shrink-0 text-red-600" />
              <div className="font-medium leading-snug">
                {error}
              </div>
            </div>
            <button
              type="button"
              onClick={() => setError('')}
              className="shrink-0 rounded-full p-1 text-gray-400 hover:bg-red-50 hover:text-red-700 transition-colors"
              aria-label="Tutup notifikasi"
            >
              <X className="h-4 w-4" />
            </button>
          </div>
        )}

        <div className="mb-10 flex items-end justify-between gap-6">
          <div><p className="text-xs font-bold uppercase tracking-[.2em] text-[var(--gold-dark)]">Booking sesi foto</p><h1 className="mt-2 font-serif text-4xl font-medium">Siapkan momen wisudamu</h1></div>
          <div className="hidden items-center gap-2 text-xs font-semibold sm:flex">{['Pricelist', 'Form Data', 'Pembayaran', 'Konfirmasi'].map((label, index) => <div key={label} className={`rounded-full px-4 py-2 ${step >= index + 1 ? 'bg-[var(--text)] text-[var(--surface)]' : 'bg-[var(--surface2)] text-[var(--muted)]'}`}>{index + 1}. {label}</div>)}</div>
        </div>

        {step === 1 && (
          <section>
            <RegionSwitcher region={region} detecting={detecting} onSwitch={setRegion} />
            {loading ? (
              <div className="flex justify-center py-24">
                <Loader2 className="h-7 w-7 animate-spin text-[var(--gold-dark)]" />
              </div>
            ) : (
              <PricelistGallery
                packages={packages}
                selectedCode={selectedCode}
                region={region}
                promoSettings={promoSettings}
                onSelectPackage={(code) => {
                  setSelectedCode(code);
                  setStep(2);
                  window.scrollTo({ top: 0, behavior: 'smooth' });
                }}
              />
            )}
          </section>
        )}

        {step === 2 && selectedPackage && (
          <div className="grid gap-8 lg:grid-cols-[300px_1fr]">
            <aside className="flex h-fit flex-col gap-6 lg:sticky lg:top-28">
              <div className="rounded-2xl border border-[var(--line)] bg-[var(--surface)] p-6">
                <h3 className="mb-4 text-xs font-bold uppercase tracking-wider text-[var(--muted)]">Langkah Booking</h3>
                <div className="relative">
                  <div className="absolute bottom-4 left-3.5 top-4 w-[2px] bg-[var(--line)]"></div>
                  {[{ step: 1, label: 'Pilih Paket' }, { step: 2, label: 'Form Data' }, { step: 3, label: 'Pembayaran' }, { step: 4, label: 'Konfirmasi' }].map(s => (
                    <div key={s.step} className="relative z-10 mb-6 flex items-center gap-4 last:mb-0">
                      <div className={`flex h-7 w-7 shrink-0 items-center justify-center rounded-full border text-xs font-bold ${step === s.step ? 'border-[var(--gold)] text-[var(--gold)] bg-[var(--surface)]' : step > s.step ? 'border-[var(--green)] text-[var(--green)] bg-[var(--surface)]' : 'border-[var(--line)] text-[var(--muted)] bg-[var(--surface)]'}`}>
                        {step > s.step ? <Check className="h-4 w-4" /> : s.step}
                      </div>
                      <span className={`text-sm font-semibold ${step === s.step ? 'text-orange-600' : step > s.step ? 'text-[var(--text)]' : 'text-[var(--muted)]'}`}>{s.label}</span>
                    </div>
                  ))}
                </div>
              </div>
              <div className="rounded-2xl border border-[var(--line)] bg-[var(--surface)] p-5">
                <div className="relative aspect-[4/3] overflow-hidden rounded-xl">
                  {selectedPackage.image_path?.match(/\.(mp4|webm)$/i) ? (
                    <video src={getImageUrl(selectedPackage.image_path)} autoPlay loop muted playsInline className="absolute inset-0 h-full w-full object-cover" />
                  ) : (
                    <img src={getImageUrl(selectedPackage.image_path)} alt={selectedPackage.name} className="absolute inset-0 h-full w-full object-cover" />
                  )}
                </div>
                <h2 className="mt-5 font-serif text-2xl font-semibold">{selectedPackage.name}</h2>
                <div className="mt-1 flex flex-wrap items-baseline gap-2">
                  <p className="font-bold text-[var(--gold-dark)]">{formatRupiah(displayAmount)}</p>
                  {activePromoDiscount > 0 && (
                    <span className="text-xs text-[var(--muted)] line-through">{formatRupiah(basePackageAmount)}</span>
                  )}
                </div>
                {isOutOfTown && selectedPackage.price_out_of_town > 0 && activePromoDiscount === 0 && (
                  <p className="text-xs text-[var(--muted)] line-through">{formatRupiah(selectedPackage.price)}</p>
                )}
                {activePromoDiscount > 0 && (
                  <p className="mt-1.5 inline-flex items-center gap-1 rounded-full bg-emerald-50 px-2.5 py-0.5 text-[11px] font-bold text-emerald-700 border border-emerald-200">
                    <Sparkles className="h-3 w-3" /> Hemat {formatRupiah(activePromoDiscount)}
                  </p>
                )}
                {activeBonusPhotos > 0 && (
                  <p className="mt-1.5 inline-flex items-center gap-1 rounded-full bg-amber-50 px-2.5 py-0.5 text-[11px] font-bold text-amber-800 border border-amber-200">
                    <Gift className="h-3 w-3" /> Bonus +{activeBonusPhotos} Foto Edit
                  </p>
                )}
                <p className="mt-4 text-xs leading-5 text-[var(--muted)]">
                  Kuota pilihan setelah sesi: {selectedPackage.edited_photos + activeBonusPhotos} foto
                  {activeBonusPhotos > 0 ? ` (${selectedPackage.edited_photos} + ${activeBonusPhotos} bonus)` : ''}.
                </p>
                <button onClick={() => setStep(1)} className="btn-secondary mt-5 w-full px-4 py-2.5 text-sm"><ArrowLeft className="h-4 w-4" /> Ubah Paket</button>
              </div>
            </aside>
            <form noValidate onSubmit={proceedToPayment} className="rounded-2xl border border-[var(--line)] bg-[var(--surface)] p-6 sm:p-8">
              <button
                type="button"
                onClick={() => {
                  setStep(1);
                  window.scrollTo({ top: 0, behavior: 'smooth' });
                }}
                className="mb-4 inline-flex items-center gap-2 text-xs font-bold uppercase tracking-wider text-[var(--gold-dark)] hover:underline"
              >
                <ArrowLeft className="h-4 w-4" /> Kembali ke Pilih Paket
              </button>
              <h2 className="font-serif text-3xl font-medium">Lengkapi data dirimu</h2><p className="mt-2 text-sm text-[var(--muted)]">Kami menggunakan data ini untuk mengatur jadwal dan menghubungimu.</p>
              <div className="mt-8 grid gap-5">
                <Field label="Nama Lengkap" error={fieldErrors.full_name}>
                  <input
                    required
                    data-field="full_name"
                    aria-invalid={Boolean(fieldErrors.full_name)}
                    value={form.full_name}
                    onChange={e => updateField('full_name', e.target.value)}
                    className="field"
                    placeholder="Nama lengkap"
                  />
                </Field>
                <Field
                  label="Asal Kampus"
                  error={fieldErrors.campus_name}
                  hint="Pilih dari saran otomatis atau ketik nama/singkatan kampusmu (cth: UNHAS, UNM, UIN, UMI)."
                >
                  <CampusAutocomplete
                    value={form.campus_name}
                    onChange={val => updateField('campus_name', val)}
                    ariaInvalid={Boolean(fieldErrors.campus_name)}
                    dataField="campus_name"
                    className="field"
                    placeholder="Contoh: Universitas Hasanuddin (UNHAS)"
                  />
                </Field>
                <div>
                  <Field
                    label="No. WhatsApp"
                    error={fieldErrors.whatsapp}
                    hint="Nomor disimpan hanya angka (tanda '+' dan '-' otomatis dihapus). Pastikan nomor WhatsApp aktif."
                  >
                    <input
                      required
                      data-field="whatsapp"
                      type="tel"
                      inputMode="numeric"
                      pattern="[0-9]*"
                      autoComplete="tel"
                      aria-invalid={Boolean(fieldErrors.whatsapp)}
                      value={form.whatsapp}
                      onPaste={e => {
                        e.preventDefault();
                        const text = e.clipboardData.getData('text');
                        const { cleaned, hadSymbols } = cleanWhatsAppNumber(text);
                        updateField('whatsapp', cleaned);
                        if (hadSymbols) {
                          setPhoneNotice("Tanda '+' dan '-' otomatis dihapus. Nomor diformat menjadi angka.");
                        } else {
                          setPhoneNotice('');
                        }
                      }}
                      onChange={e => {
                        const { cleaned, hadSymbols } = cleanWhatsAppNumber(e.target.value);
                        updateField('whatsapp', cleaned);
                        if (hadSymbols) {
                          setPhoneNotice("Tanda '+' dan '-' otomatis dihapus.");
                        }
                      }}
                      className="field"
                      placeholder="Contoh: 081234567890"
                    />
                    {phoneNotice && (
                      <div role="status" className="mt-1.5 flex items-center gap-1.5 text-xs font-semibold text-amber-700 bg-amber-50 border border-amber-200 px-2.5 py-1.5 rounded-lg animate-in fade-in slide-in-from-top-1">
                        <AlertCircle className="h-3.5 w-3.5 shrink-0 text-amber-600" />
                        <span>{phoneNotice}</span>
                      </div>
                    )}
                  </Field>
                </div>

                {/* Wajib Follow Instagram / TikTok */}
                <div className="rounded-2xl border border-[var(--line)] bg-[var(--surface2)]/60 p-4 sm:p-5" data-field="social_username">
                  <div className="flex flex-wrap items-center justify-between gap-2 mb-3">
                    <div>
                      <p className="text-sm font-bold text-[var(--text)]">
                        Akun Sosial Media & Follow Resmi {promoSettings.require_social_follow && <span className="text-red-500">*</span>}
                      </p>
                      <p className="text-[11px] text-[var(--muted)]">
                        Wajib follow salah satu akun resmi Kleiora.grads (untuk syarat promo & penandaan hasil foto).
                      </p>
                    </div>
                    <div className="flex flex-wrap gap-2">
                      <a
                        href={`https://instagram.com/${promoSettings.instagram_username.replace(/^@/, '')}`}
                        target="_blank"
                        rel="noreferrer"
                        className="inline-flex items-center gap-1 rounded-full border border-[var(--gold)] bg-[var(--surface)] px-3 py-1.5 text-[11px] font-bold text-[var(--gold-dark)] hover:bg-[var(--gold-dark)] hover:text-white transition"
                      >
                        Follow IG @{promoSettings.instagram_username.replace(/^@/, '')} <ExternalLink className="h-3 w-3" />
                      </a>
                      <a
                        href={`https://www.tiktok.com/@${promoSettings.tiktok_username.replace(/^@/, '')}`}
                        target="_blank"
                        rel="noreferrer"
                        className="inline-flex items-center gap-1 rounded-full border border-[var(--gold)] bg-[var(--surface)] px-3 py-1.5 text-[11px] font-bold text-[var(--gold-dark)] hover:bg-[var(--gold-dark)] hover:text-white transition"
                      >
                        Follow TikTok @{promoSettings.tiktok_username.replace(/^@/, '')} <ExternalLink className="h-3 w-3" />
                      </a>
                    </div>
                  </div>

                  <div className="grid gap-3 sm:grid-cols-[150px_1fr]">
                    <select
                      value={form.social_platform}
                      onChange={e => updateField('social_platform', e.target.value as 'instagram' | 'tiktok')}
                      className="field"
                    >
                      <option value="instagram">Instagram</option>
                      <option value="tiktok">TikTok</option>
                    </select>
                    <input
                      type="text"
                      aria-invalid={Boolean(fieldErrors.social_username)}
                      value={form.social_username}
                      onChange={e => updateField('social_username', e.target.value)}
                      className="field"
                      placeholder={form.social_platform === 'instagram' ? 'Username IG kamu (cth: @nama.wisuda)' : 'Username TikTok kamu (cth: @nama.wisuda)'}
                    />
                  </div>

                  <label className="mt-3 flex items-start gap-2.5 cursor-pointer select-none">
                    <input
                      type="checkbox"
                      checked={form.social_followed}
                      onChange={e => updateField('social_followed', e.target.checked)}
                      className="mt-0.5 h-4 w-4 rounded border-gray-300 text-[var(--gold)] focus:ring-[var(--gold)]"
                    />
                    <span className="text-xs leading-relaxed text-[var(--text)]">
                      Saya sudah mem-follow akun resmi <strong>{form.social_platform === 'instagram' ? `Instagram @${promoSettings.instagram_username.replace(/^@/, '')}` : `TikTok @${promoSettings.tiktok_username.replace(/^@/, '')}`}</strong> dan tidak akan unfollow hingga sesi foto selesai.
                    </span>
                  </label>

                  {fieldErrors.social_username && (
                    <div role="alert" className="mt-2 flex items-center gap-1.5 text-xs font-semibold text-red-600 animate-in fade-in slide-in-from-top-1">
                      <AlertCircle className="h-3.5 w-3.5 shrink-0 text-red-500" />
                      <span>{fieldErrors.social_username}</span>
                    </div>
                  )}
                </div>

                <div className="grid gap-5 sm:grid-cols-2">
                  <div>
                    <Field
                      label={<span className="flex items-center gap-1.5"><Calendar className="h-4 w-4 text-[var(--gold)]" /> Tanggal Sesi Foto</span>}
                      error={fieldErrors.session_date}
                      hint="Format: dd/mm/yyyy (Sesuai pengaturan perangkat Anda)"
                    >
                      <input
                        required
                        data-field="session_date"
                        type="date"
                        min={todayInMakassar()}
                        aria-invalid={Boolean(fieldErrors.session_date)}
                        value={form.session_date}
                        onChange={e => updateField('session_date', e.target.value)}
                        className="field"
                      />
                    </Field>
                  </div>
                  <div>
                    <Field
                      label={<span className="flex items-center gap-1.5"><Clock className="h-4 w-4 text-[var(--gold)]" /> Jam Sesi Foto</span>}
                      error={fieldErrors.session_hour}
                      hint="Pilih jam mulai sesi foto (sistem otomatis memberi jeda 1 jam sebelum & sesudah sesi agar jadwal tidak padat)."
                    >
                      <select
                        required
                        data-field="session_hour"
                        disabled={!form.session_date || slotsLoading}
                        aria-invalid={Boolean(fieldErrors.session_hour)}
                        value={form.session_hour}
                        onChange={e => updateField('session_hour', e.target.value)}
                        className="field"
                      >
                        <option value="">{slotsLoading ? 'Memeriksa...' : 'Pilih jam'}</option>
                        {slots.map(slot => (
                          <option key={slot.hour} value={slot.hour} disabled={!slot.available}>
                            {slot.hour}.00 WITA{slot.available ? '' : ' — penuh'}
                          </option>
                        ))}
                      </select>
                    </Field>
                  </div>
                </div>

                {/* Info Early Bird & Input Kode Referral Teman */}
                {(promoSettings.early_bird_enabled || promoSettings.referral_enabled) && (
                  <div className="rounded-2xl border border-[var(--gold)]/60 bg-[var(--gold-glow)] p-4 sm:p-5 space-y-3.5" data-field="referral_code">
                    <div className="flex items-center gap-2">
                      <Gift className="h-4 w-4 text-[var(--gold-dark)] shrink-0" />
                      <h3 className="text-sm font-bold text-[var(--text)]">Promo Early Bird & Kode Referral Teman</h3>
                    </div>

                    {/* Status Early Bird */}
                    {promoSettings.early_bird_enabled && (
                      selectedPackage.promo_enabled && (selectedPackage.promo_discount || 0) > 0 ? (
                        isEarlyBirdEligible ? (
                          <div className="flex items-start gap-2 rounded-xl border border-emerald-200 bg-emerald-50 p-3 text-xs text-emerald-800">
                            <CheckCircle2 className="mt-0.5 h-4 w-4 shrink-0 text-emerald-600" />
                            <div>
                              <strong>Promo Early Bird Aktif!</strong> Kamu otomatis hemat <strong>{formatRupiah(selectedPackage.promo_discount)}</strong> karena jadwal sesi dipilih minimal H-{promoSettings.early_bird_min_days}.
                            </div>
                          </div>
                        ) : (
                          <p className="text-xs text-[var(--muted)] leading-relaxed">
                            💡 Pilih tanggal sesi minimal <strong>H-{promoSettings.early_bird_min_days}</strong> dari hari ini untuk otomatis mendapat <strong>Diskon Early Bird {formatRupiah(selectedPackage.promo_discount)}</strong> pada paket {selectedPackage.name}.
                          </p>
                        )
                      ) : (
                        <p className="text-xs text-[var(--muted)] leading-relaxed">
                          💡 Potongan harga <strong>Early Bird</strong> berlaku pada paket berpromo (seperti Platinum / Exclusive).{selectedPackage.promo_enabled && (selectedPackage.referral_extra_photos || 0) > 0 ? ` Untuk ${selectedPackage.name}, gunakan Kode Referral teman di bawah agar kalian berdua mendapat bonus +${selectedPackage.referral_extra_photos} extra foto edit!` : ''}
                        </p>
                      )
                    )}

                    {/* Input Kode Referral */}
                    {promoSettings.referral_enabled && (
                      <div>
                        <label className="mb-1.5 block text-xs font-bold text-[var(--text)]">
                          Punya Kode Referral Teman? <span className="font-normal text-[var(--muted)]">(Opsional)</span>
                        </label>
                        <div className="flex gap-2">
                          <input
                            type="text"
                            value={form.referral_code}
                            onChange={e => {
                              const upper = e.target.value.toUpperCase();
                              updateField('referral_code', upper);
                              if (referralInfo && referralInfo.code !== upper.trim()) {
                                setReferralInfo(null);
                              }
                              if (referralError) setReferralError('');
                            }}
                            className="field font-mono uppercase"
                            placeholder="Contoh: KLR-PKG-081226-081"
                          />
                          {isReferralValid ? (
                            <button
                              type="button"
                              onClick={() => {
                                updateField('referral_code', '');
                                setReferralInfo(null);
                                setReferralError('');
                              }}
                              className="btn-secondary shrink-0 px-4 py-2 text-xs"
                            >
                              Hapus
                            </button>
                          ) : (
                            <button
                              type="button"
                              disabled={referralChecking || !form.referral_code.trim()}
                              onClick={() => verifyReferralCode(form.referral_code, false)}
                              className="btn-primary shrink-0 px-4 py-2 text-xs disabled:opacity-50"
                            >
                              {referralChecking ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : 'Pakai Kode'}
                            </button>
                          )}
                        </div>

                        {referralError && (
                          <div role="alert" className="mt-2 flex items-center gap-1.5 text-xs font-semibold text-red-600">
                            <AlertCircle className="h-3.5 w-3.5 shrink-0" />
                            <span>{referralError}</span>
                          </div>
                        )}

                        {isReferralValid && referralInfo && (
                          <div className="mt-2 flex items-start gap-2 rounded-xl border border-emerald-200 bg-emerald-50 p-3 text-xs text-emerald-800">
                            <CheckCircle2 className="mt-0.5 h-4 w-4 shrink-0 text-emerald-600" />
                            <div>
                              <strong>Kode Referral milik {referralInfo.referrer_name} berhasil dipasang!</strong>{' '}
                              {selectedPackage.promo_enabled && (selectedPackage.promo_discount || 0) > 0
                                ? isEarlyBirdEligible
                                  ? `Potongan paketmu tetap ${formatRupiah(selectedPackage.promo_discount)} (tidak digabung), dan ${referralInfo.referrer_name} akan mendapat bonus cashback referral setelah pembayaranmu terverifikasi.`
                                  : `Kamu mendapat potongan langsung ${formatRupiah(selectedPackage.promo_discount)}!`
                                : selectedPackage.promo_enabled && (selectedPackage.referral_extra_photos || 0) > 0
                                ? `Kamu dan ${referralInfo.referrer_name} masing-masing mendapat bonus +${selectedPackage.referral_extra_photos} extra foto edit!`
                                : `Paket ini sedang tidak termasuk dalam program bonus promo; pilih paket berpromo untuk menikmati keuntungan kode referral.`}
                            </div>
                          </div>
                        )}
                      </div>
                    )}
                  </div>
                )}
                <div>
                  <Field
                    label={<span className="flex items-center gap-1.5"><MapPin className="h-4 w-4 text-[var(--gold)]" /> Lokasi Sesi Foto</span>}
                    error={fieldErrors.session_location}
                    hint={<>Ketik nama lokasi dan pilih dari saran, atau cari di <a href="https://maps.google.com" target="_blank" rel="noreferrer" className="font-semibold text-[var(--gold-dark)] hover:underline">Google Maps &rarr;</a></>}
                  >
                    <div data-field="session_location">
                      <LocationAutocomplete
                        value={form.session_location}
                        onChange={val => updateField('session_location', val)}
                        placeholder="Contoh: Pantai Losari, Makassar"
                        className="field"
                        ariaInvalid={Boolean(fieldErrors.session_location)}
                      />
                    </div>
                  </Field>
                </div>
              </div>
              <div className="mt-5"><Field label="Catatan (opsional)"><textarea rows={3} value={form.notes} onChange={e => setForm({...form, notes:e.target.value})} className="field resize-none" placeholder="Informasi tambahan untuk tim kami" /></Field></div>
              <div className="mt-8 flex flex-col-reverse gap-3 sm:flex-row sm:items-center">
                <button
                  type="button"
                  onClick={() => {
                    setStep(1);
                    window.scrollTo({ top: 0, behavior: 'smooth' });
                  }}
                  disabled={submitting}
                  className="btn-secondary w-full px-7 py-4 sm:w-auto"
                >
                  <ArrowLeft className="h-4 w-4" /> Kembali
                </button>
                <button
                  type="submit"
                  disabled={submitting}
                  className="btn-primary w-full flex-1 px-7 py-4 disabled:opacity-50"
                >
                  {submitting ? <Loader2 className="h-4 w-4 animate-spin" /> : ''} Lanjut ke Pembayaran &rarr;
                </button>
              </div>
            </form>
          </div>
        )}

        {step === 3 && selectedPackage && (
          <div className="grid gap-8 lg:grid-cols-[300px_1fr]">
            <aside className="flex h-fit flex-col gap-6 lg:sticky lg:top-28">
              <div className="rounded-2xl border border-[var(--line)] bg-[var(--surface)] p-6">
                <h3 className="mb-6 font-bold">Langkah Booking</h3>
                <div className="flex flex-col gap-4">
                  {[ { step: 1, label: 'Pilih Paket' }, { step: 2, label: 'Form Data' }, { step: 3, label: 'Pembayaran' }, { step: 4, label: 'Konfirmasi' } ].map(s => (
                    <div key={s.step} className="flex items-center gap-4">
                      <div className={`flex h-7 w-7 shrink-0 items-center justify-center rounded-full border text-xs font-bold ${step === s.step ? 'border-[var(--gold)] text-[var(--gold)] bg-[var(--surface)]' : step > s.step ? 'border-[var(--green)] text-[var(--green)] bg-[var(--surface)]' : 'border-[var(--line)] text-[var(--muted)] bg-[var(--surface)]'}`}>
                        {step > s.step ? <Check className="h-4 w-4" /> : s.step}
                      </div>
                      <span className={`text-sm font-semibold ${step === s.step ? 'text-orange-600' : step > s.step ? 'text-[var(--text)]' : 'text-[var(--muted)]'}`}>{s.label}</span>
                    </div>
                  ))}
                </div>
              </div>
              <div className="rounded-2xl border border-[var(--line)] bg-[var(--surface)] p-6">
                <h3 className="mb-4 text-xs font-bold uppercase tracking-wider text-[var(--muted)]">Rangkuman Pesanan</h3>
                <div className="flex items-center gap-3">
                  <div className="relative h-12 w-12 shrink-0 overflow-hidden rounded-lg bg-[var(--surface2)]">
                    {selectedPackage.image_path?.match(/\.(mp4|webm)$/i) ? (
                      <video src={getImageUrl(selectedPackage.image_path)} autoPlay loop muted playsInline className="absolute inset-0 h-full w-full object-cover" />
                    ) : (
                      <img src={getImageUrl(selectedPackage.image_path)} alt={selectedPackage.name} className="absolute inset-0 h-full w-full object-cover" />
                    )}
                  </div>
                  <div>
                    <p className="font-bold">{selectedPackage.name}</p>
                    <div className="flex flex-wrap items-baseline gap-1.5">
                      <p className="text-sm font-bold text-[var(--gold-dark)]">{formatRupiah(displayAmount)}</p>
                      {activePromoDiscount > 0 && (
                        <span className="text-[11px] text-[var(--muted)] line-through">{formatRupiah(basePackageAmount)}</span>
                      )}
                    </div>
                    {isOutOfTown && selectedPackage.price_out_of_town > 0 && activePromoDiscount === 0 && (
                      <p className="text-[11px] text-[var(--muted)] line-through">{formatRupiah(selectedPackage.price)}</p>
                    )}
                  </div>
                </div>
                <hr className="my-4 border-[var(--line)]" />
                <div className="grid grid-cols-[85px_1fr] gap-y-2 text-xs">
                  <span className="text-[var(--muted)]">Nama</span><span className="text-right font-medium">{bookingDetails.full_name}</span>
                  <span className="text-[var(--muted)]">Kampus</span><span className="text-right font-medium">{bookingDetails.campus_name}</span>
                  <span className="text-[var(--muted)]">No. WA</span><span className="text-right font-medium">{bookingDetails.whatsapp}</span>
                  {(booking?.social_username || form.social_username) && (
                    <>
                      <span className="text-[var(--muted)]">{(booking?.social_platform || form.social_platform) === 'tiktok' ? 'TikTok' : 'Instagram'}</span>
                      <span className="text-right font-medium">@{(booking?.social_username || form.social_username).replace(/^@+/, '')}</span>
                    </>
                  )}
                  <span className="text-[var(--muted)]">Tanggal</span><span className="text-right font-medium">{bookingDetails.session_date ? new Date(bookingDetails.session_date).toLocaleDateString('id-ID', { day: '2-digit', month: 'short', year: 'numeric' }) : '-'}</span>
                  <span className="text-[var(--muted)]">Jam</span><span className="text-right font-medium">{bookingDetails.session_hour}.00 WITA</span>
                  <span className="text-[var(--muted)]">Lokasi</span><span className="text-right font-medium">{bookingDetails.session_location}</span>
                  {activePromoDiscount > 0 && (
                    <>
                      <span className="text-emerald-700 font-semibold">Diskon Promo</span>
                      <span className="text-right font-bold text-emerald-700">-{formatRupiah(activePromoDiscount)}</span>
                    </>
                  )}
                  {activeBonusPhotos > 0 && (
                    <>
                      <span className="text-amber-800 font-semibold">Bonus Foto</span>
                      <span className="text-right font-bold text-amber-800">+{activeBonusPhotos} file edit</span>
                    </>
                  )}
                  <span className="text-[var(--muted)]">Opsi Bayar</span><span className="text-right font-medium">{bookingDetails.payment_type === 'dp' ? 'Down Payment (Setengah Harga)' : bookingDetails.payment_type === 'dp_custom' ? 'DP Custom' : 'Pembayaran Penuh'}</span>
                </div>
                <div className="mt-4 flex items-center justify-between rounded-lg bg-[var(--surface2)] p-3 text-sm font-bold">
                  <span>Harus Bayar</span>
                  <span className="text-[var(--gold-dark)]">{formatRupiah(booking?.amount_due ?? (form.payment_type === 'dp' ? Math.floor(displayAmount / 2) : form.payment_type === 'dp_custom' ? form.custom_dp_amount : displayAmount))}</span>
                </div>
              </div>
            </aside>

            <div className="rounded-2xl border border-[var(--line)] bg-[var(--surface)] p-6 sm:p-8">
              <h2 className="font-serif text-3xl font-medium">Lakukan Pembayaran</h2>
              <p className="mt-2 text-sm text-[var(--muted)]">Selesaikan pembayaran untuk mengamankan booking-mu.</p>
              
              <div className="mt-6 flex flex-col justify-between rounded-xl bg-orange-50 p-5 sm:flex-row sm:items-center">
                <div>
                  <p className="text-xs font-bold uppercase tracking-wider text-orange-600">Selesaikan pembayaran dalam</p>
                  <p className="mt-1 text-3xl font-bold text-orange-600">{displayMinutes} : {displaySeconds}</p>
                </div>
                <p className="mt-3 text-xs text-orange-700 sm:mt-0 sm:max-w-[200px] sm:text-right">Jika waktu habis, data booking tidak akan tersimpan. Silakan lakukan booking ulang.</p>
              </div>

              {/* Opsi Pembayaran (Lunas / DP / DP Custom) */}
              {!booking && (
                <div className="mt-8">
                  <h3 className="mb-4 font-bold">Opsi Pembayaran</h3>
                  <div className="grid gap-4 sm:grid-cols-3">
                    <label className={`cursor-pointer rounded-xl border p-5 transition-colors ${form.payment_type === 'full' ? 'border-[var(--gold)] bg-[var(--gold-glow)]' : 'border-[var(--line)] hover:border-[var(--gold)]'}`}>
                      <input type="radio" className="hidden" checked={form.payment_type === 'full'} onChange={() => setForm({...form, payment_type:'full'})} />
                      <p className="text-sm font-medium text-[var(--muted)]">Lunas</p>
                      <div className="mt-1 flex flex-wrap items-baseline gap-2">
                        <p className="text-xl font-bold">{formatRupiah(displayAmount)}</p>
                        {activePromoDiscount > 0 && (
                          <span className="text-xs text-[var(--muted)] line-through">{formatRupiah(basePackageAmount)}</span>
                        )}
                      </div>
                      {activePromoDiscount > 0 && (
                        <p className="mt-1 text-[11px] font-semibold text-emerald-700">Hemat {formatRupiah(activePromoDiscount)}</p>
                      )}
                    </label>
                    <label className={`cursor-pointer rounded-xl border p-5 transition-colors ${form.payment_type === 'dp' ? 'border-[var(--gold)] bg-[var(--gold-glow)]' : 'border-[var(--line)] hover:border-[var(--gold)]'}`}>
                      <input type="radio" className="hidden" checked={form.payment_type === 'dp'} onChange={() => setForm({...form, payment_type:'dp'})} />
                      <p className="text-sm font-medium text-[var(--muted)]">DP 50%</p>
                      <div className="mt-1 flex flex-wrap items-baseline gap-2">
                        <p className="text-xl font-bold">{formatRupiah(Math.floor(displayAmount / 2))}</p>
                        {activePromoDiscount > 0 && (
                          <span className="text-xs text-[var(--muted)] line-through">{formatRupiah(Math.floor(basePackageAmount / 2))}</span>
                        )}
                      </div>
                      {activePromoDiscount > 0 && (
                        <p className="mt-1 text-[11px] font-semibold text-emerald-700">Setelah diskon promo</p>
                      )}
                    </label>
                    <label className={`cursor-pointer rounded-xl border p-5 transition-colors ${form.payment_type === 'dp_custom' ? 'border-[var(--gold)] bg-[var(--gold-glow)]' : 'border-[var(--line)] hover:border-[var(--gold)]'}`}>
                      <input type="radio" className="hidden" checked={form.payment_type === 'dp_custom'} onChange={() => setForm({...form, payment_type:'dp_custom'})} />
                      <p className="text-sm font-medium text-[var(--muted)]">DP Custom</p>
                      {form.payment_type !== 'dp_custom' && <p className="mt-1 text-xs text-[var(--muted)]">Input manual (Min 50k)</p>}
                      {form.payment_type === 'dp_custom' && (
                        <div className="mt-3" data-field="custom_dp_amount">
                          <input
                            type="text"
                            inputMode="numeric"
                            min="50000"
                            max={displayAmount}
                            value={dpRawInput}
                            onChange={e => {
                              const raw = e.target.value.replace(/\D/g, '');
                              const num = parseInt(raw) || 0;
                              setDpRawInput(raw === '' ? '' : num.toLocaleString('id-ID'));
                              setForm({...form, custom_dp_amount: num});
                              if (dpCustomError) setDpCustomError('');
                            }}
                            className={`w-full rounded-lg border bg-[var(--surface2)] p-2 text-sm focus:outline-none ${
                              dpCustomError ? 'border-red-500 bg-red-50/50 ring-1 ring-red-500' : 'border-[var(--line)] focus:border-[var(--gold)]'
                            }`}
                            placeholder="Nominal (Min 50.000)"
                          />
                          {form.custom_dp_amount > 0 && !dpCustomError && (
                            <p className="mt-1 text-xs text-[var(--muted)]">= {formatRupiah(form.custom_dp_amount)}</p>
                          )}
                          {dpCustomError && (
                            <div role="alert" className="mt-1.5 flex items-center gap-1.5 text-xs font-semibold text-red-600 animate-in fade-in slide-in-from-top-1">
                              <AlertCircle className="h-3.5 w-3.5 shrink-0 text-red-500" />
                              <span>{dpCustomError}</span>
                            </div>
                          )}
                        </div>
                      )}
                    </label>
                  </div>
                </div>
              )}

              {/* Pilih Metode Pembayaran */}
              <div className="mt-8">
                <div className="flex items-center justify-between mb-4">
                  <h3 className="font-bold">Pilih Metode Pembayaran</h3>
                  {booking && (
                    <span className="text-xs font-semibold text-[var(--gold-dark)]">
                      Bisa diganti jika bermasalah
                    </span>
                  )}
                </div>
                <div className="grid gap-4 sm:grid-cols-3" data-field="payment_methods">
                  {[
                    { id: 'qris', title: 'QRIS Otomatis', desc: 'Instant & Konfirmasi Otomatis', icon: <QrCode className="h-6 w-6 text-[var(--gold-dark)]" /> },
                    { id: 'transfer', title: 'Transfer Bank', desc: 'BCA, Mandiri, BRI, SeaBank', icon: <Landmark className="h-6 w-6" /> },
                    { id: 'ewallet', title: 'E-Wallet', desc: 'DANA, ShopeePay, OVO', icon: <Wallet className="h-6 w-6" /> }
                  ].map(method => (
                    <label key={method.id} className={`flex cursor-pointer gap-3 rounded-xl border p-4 transition-colors ${paymentMethod === method.id ? 'border-[var(--text)] bg-[var(--surface2)] shadow-sm ring-1 ring-[var(--text)]' : 'border-[var(--line)] hover:border-[var(--text)]'}`}>
                      <input type="radio" className="hidden" checked={paymentMethod === method.id} onChange={() => { setPaymentMethod(method.id); if (paymentMethodError) setPaymentMethodError(''); }} />
                      <div className="flex shrink-0 items-center justify-center">{method.icon}</div>
                      <div>
                        <p className="font-bold text-sm">{method.title}</p>
                        <p className="text-xs text-[var(--muted)]">{method.desc}</p>
                      </div>
                    </label>
                  ))}
                </div>
                {paymentMethodError && (
                  <div role="alert" className="mt-3 flex items-center gap-1.5 text-xs font-semibold text-red-600 bg-red-50 border border-red-200 p-2.5 rounded-xl animate-in fade-in slide-in-from-top-1">
                    <AlertCircle className="h-4 w-4 shrink-0 text-red-500" />
                    <span>{paymentMethodError}</span>
                  </div>
                )}
              </div>

              {/* Rincian QRIS */}
              {paymentMethod === 'qris' && (
                <div className="mt-8 rounded-xl border border-[var(--line)] bg-[var(--surface2)] p-5 sm:p-6 text-center">
                  <div className="flex justify-center items-center gap-2 mb-2">
                    <QrCode className="h-6 w-6 text-[var(--gold-dark)]" />
                    <h3 className="font-bold text-lg">Pembayaran QRIS</h3>
                  </div>
                  <p className="text-sm text-[var(--muted)]">Scan via aplikasi bank atau e-wallet pilihanmu. Sistem mengonfirmasi pembayaran secara otomatis tanpa perlu mengunggah bukti transfer.</p>

                  {booking && (
                    <div className="mt-5 rounded-xl bg-[var(--surface)] p-4 text-left border border-[var(--line)]">
                      <p className="font-mono text-xs text-[var(--muted)]">Kode Booking: <strong className="text-[var(--text)]">{booking.code}</strong></p>
                      <p className="mt-1 text-sm font-semibold">{booking.full_name} · {booking.package.name}</p>
                      <p className="mt-2 text-2xl font-bold text-[var(--gold-dark)]">{formatRupiah(booking.amount_due)}</p>
                    </div>
                  )}

                  {qrImage && qrAvailable && timeLeft > 0 && (
                    <div className="mt-6 text-center">
                      <img src={qrImage} alt="QRIS pembayaran booking" className="mx-auto w-full max-w-xs rounded-xl bg-white p-4 shadow-sm" />
                      <a href={qrImage} download={`QRIS-${booking?.code}.png`} className="btn-secondary mt-4 inline-flex items-center gap-2 px-6 py-3 text-sm font-medium"><Download className="h-4 w-4" />Unduh QRIS PNG</a>
                    </div>
                  )}
                  {booking && <p className="mt-4 text-xs text-[var(--muted)]">Periksa status pembayaran secara berkala atau biarkan halaman ini terbuka untuk verifikasi otomatis.</p>}

                  {booking && <p className="mt-4 text-xs text-[var(--muted)]">Jika QRIS kendala/tidak muncul, pilih <strong>Transfer Bank</strong> atau <strong>E-Wallet</strong> di atas untuk kirim bukti bayar manual.</p>}
                </div>
              )}

              {/* Rincian Transfer Bank / E-Wallet Manual */}
              {!booking && paymentMethod !== 'qris' && <p className="mt-6 text-sm text-[var(--muted)]">Klik reservasi terlebih dahulu untuk memastikan slot tersedia dan melihat tujuan pembayaran. Batas pengiriman bukti adalah 30 menit sejak reservasi berhasil.</p>}
              {booking && paymentMethod !== 'qris' && timeLeft === 0 && booking.payment_status === 'pending' && <p className="mt-6 rounded-xl border border-orange-200 bg-orange-50 p-4 text-sm text-orange-800">Reservasi berakhir. Jangan transfer untuk booking ini. Jika sudah membayar, hubungi admin dengan kode {booking.code} sebelum membuat booking baru.</p>}
              {booking && booking.status === 'pending_payment' && timeLeft > 0 && (paymentMethod === 'transfer' || paymentMethod === 'ewallet') && (
                <div className="mt-8 rounded-xl border border-[var(--line)] bg-[var(--surface2)] p-5 sm:p-6">
                  <p className="mb-5 text-xs text-[var(--muted)]">Kode: {booking.code} · Sisa waktu: {Math.floor(timeLeft / 60)}m {timeLeft % 60}s. Metode pembayaran terkunci. Kirim bukti sebelum reservasi berakhir; hubungi admin jika sudah membayar tetapi tidak dapat mengunggah.</p>
                  {paymentMethod === 'transfer' && (
                    <>
                      <h3 className="mb-4 font-bold">Detail Rekening Transfer Bank</h3>
                      <div className="rounded-xl border border-[var(--line)] bg-[var(--surface)] p-5">
                        <div className="mb-4">
                          <p className="text-xs font-bold uppercase tracking-wider text-[var(--muted)]">BANK BCA</p>
                          <div className="mt-1 flex items-center justify-between">
                            <p className="text-xl font-bold">7685839920</p>
                            <button type="button" onClick={() => copyToClipboard('7685839920')} className="flex items-center gap-1.5 rounded-lg bg-[var(--surface2)] px-3 py-1.5 text-xs font-medium text-[var(--text)] transition hover:bg-[var(--line)]">
                              {copiedText === '7685839920' ? <><Check className="h-3 w-3 text-green-600" /> Disalin</> : <><Copy className="h-3 w-3" /> Salin</>}
                            </button>
                          </div>
                          <p className="text-xs text-[var(--muted)]">Atas Nama: <strong>MUHAMMAD NOER IKHSAN</strong></p>
                        </div>
                        <hr className="my-4 border-[var(--line)]" />
                        <div className="mb-4">
                          <p className="text-xs font-bold uppercase tracking-wider text-[var(--muted)]">BANK BRI</p>
                          <div className="mt-1 flex items-center justify-between">
                            <p className="text-xl font-bold">205301004823538</p>
                            <button type="button" onClick={() => copyToClipboard('205301004823538')} className="flex items-center gap-1.5 rounded-lg bg-[var(--surface2)] px-3 py-1.5 text-xs font-medium text-[var(--text)] transition hover:bg-[var(--line)]">
                              {copiedText === '205301004823538' ? <><Check className="h-3 w-3 text-green-600" /> Disalin</> : <><Copy className="h-3 w-3" /> Salin</>}
                            </button>
                          </div>
                          <p className="text-xs text-[var(--muted)]">Atas Nama: <strong>MUHAMMAD NOER IKHSAN</strong></p>
                        </div>
                        <hr className="my-4 border-[var(--line)]" />
                        <div className="mb-4">
                          <p className="text-xs font-bold uppercase tracking-wider text-[var(--muted)]">BANK MANDIRI</p>
                          <div className="mt-1 flex items-center justify-between">
                            <p className="text-xl font-bold">1520033239431</p>
                            <button type="button" onClick={() => copyToClipboard('1520033239431')} className="flex items-center gap-1.5 rounded-lg bg-[var(--surface2)] px-3 py-1.5 text-xs font-medium text-[var(--text)] transition hover:bg-[var(--line)]">
                              {copiedText === '1520033239431' ? <><Check className="h-3 w-3 text-green-600" /> Disalin</> : <><Copy className="h-3 w-3" /> Salin</>}
                            </button>
                          </div>
                          <p className="text-xs text-[var(--muted)]">Atas Nama: <strong>MUHAMMAD NOER IKHSAN</strong></p>
                        </div>
                        <hr className="my-4 border-[var(--line)]" />
                        <div className="mb-4">
                          <p className="text-xs font-bold uppercase tracking-wider text-[var(--muted)]">SEABANK</p>
                          <div className="mt-1 flex items-center justify-between">
                            <p className="text-xl font-bold">901773152340</p>
                            <button type="button" onClick={() => copyToClipboard('901773152340')} className="flex items-center gap-1.5 rounded-lg bg-[var(--surface2)] px-3 py-1.5 text-xs font-medium text-[var(--text)] transition hover:bg-[var(--line)]">
                              {copiedText === '901773152340' ? <><Check className="h-3 w-3 text-green-600" /> Disalin</> : <><Copy className="h-3 w-3" /> Salin</>}
                            </button>
                          </div>
                          <p className="text-xs text-[var(--muted)]">Atas Nama: <strong>MUHAMMAD NOER IKHSAN</strong></p>
                        </div>
                        <hr className="my-4 border-[var(--line)]" />
                        <div>
                          <p className="text-xs font-bold uppercase tracking-wider text-[var(--muted)]">PETUNJUK</p>
                          <p className="mt-1 text-sm text-[var(--muted)]">Transfer sesuai nominal paket terpilih. Simpan bukti transfer untuk diunggah di bawah ini.</p>
                        </div>
                      </div>
                    </>
                  )}

                  {paymentMethod === 'ewallet' && (
                    <>
                      <h3 className="mb-4 font-bold">Detail Pembayaran E-Wallet</h3>
                      <div className="rounded-xl border border-[var(--line)] bg-[var(--surface)] p-5">
                        <div className="mb-4">
                          <p className="text-xs font-bold uppercase tracking-wider text-[var(--muted)]">DANA / ShopeePay</p>
                          <div className="mt-1 flex items-center justify-between">
                            <p className="text-2xl font-bold">085757746494</p>
                            <button type="button" onClick={() => copyToClipboard('085757746494')} className="flex items-center gap-1.5 rounded-lg bg-[var(--surface2)] px-3 py-1.5 text-xs font-medium text-[var(--text)] transition hover:bg-[var(--line)]">
                              {copiedText === '085757746494' ? <><Check className="h-3 w-3 text-green-600" /> Disalin</> : <><Copy className="h-3 w-3" /> Salin</>}
                            </button>
                          </div>
                          <p className="mt-1 text-xs text-[var(--muted)]">Atas Nama: <strong>MUHAMMAD NOER IKHSAN</strong></p>
                        </div>
                        <hr className="my-4 border-[var(--line)]" />
                        <div className="mb-4">
                          <p className="text-xs font-bold uppercase tracking-wider text-[var(--muted)]">OVO</p>
                          <div className="mt-1 flex items-center justify-between">
                            <p className="text-2xl font-bold">085752528300</p>
                            <button type="button" onClick={() => copyToClipboard('085752528300')} className="flex items-center gap-1.5 rounded-lg bg-[var(--surface2)] px-3 py-1.5 text-xs font-medium text-[var(--text)] transition hover:bg-[var(--line)]">
                              {copiedText === '085752528300' ? <><Check className="h-3 w-3 text-green-600" /> Disalin</> : <><Copy className="h-3 w-3" /> Salin</>}
                            </button>
                          </div>
                          <p className="mt-1 text-xs text-[var(--muted)]">Atas Nama: <strong>MUHAMMAD NOER IKHSAN</strong></p>
                        </div>
                        <hr className="my-4 border-[var(--line)]" />
                        <div>
                          <p className="text-xs font-bold uppercase tracking-wider text-[var(--muted)]">PETUNJUK</p>
                          <p className="mt-1 text-sm text-[var(--muted)]">Transfer saldo sesuai nominal paket terpilih ke salah satu nomor di atas. Simpan screenshot/bukti pembayaran untuk diunggah di bawah ini.</p>
                        </div>
                      </div>
                    </>
                  )}

                  {/* Upload Bukti Foto */}
                  <div className="mt-6" data-field="proof_upload">
                    <h3 className="mb-3 flex items-center gap-2 font-bold"><Upload className="h-5 w-5" /> Upload Bukti Pembayaran / Transaksi</h3>
                    <label className={`flex cursor-pointer flex-col items-center justify-center rounded-xl border-2 border-dashed ${proofError ? 'border-red-400 bg-red-50/40' : 'border-[var(--line)] hover:border-[var(--gold)] hover:bg-[var(--gold-glow)]'} text-center transition-colors ${proofPreview ? 'p-4' : 'p-8'}`}>
                      {proofPreview ? (
                        <>
                          <div className="relative flex max-h-72 w-full items-center justify-center overflow-hidden rounded-xl bg-black/5">
                            <img src={proofPreview} alt="Preview bukti pembayaran" className="max-h-72 w-full object-contain" />
                            <span className="absolute right-3 top-3 rounded-full bg-black/70 px-3 py-1.5 text-[10px] font-bold text-white backdrop-blur">Klik untuk ganti</span>
                          </div>
                          <span className="mt-3 max-w-full truncate text-sm font-semibold text-[var(--text)]">{proof?.name}</span>
                        </>
                      ) : processingProof ? (
                        <>
                          <Loader2 className="mb-3 h-8 w-8 animate-spin text-[var(--gold-dark)]" />
                          <span className="text-sm font-semibold text-[var(--text)]">Memproses gambar...</span>
                        </>
                      ) : (
                        <>
                          <ImageIcon className="mb-3 h-8 w-8 text-[var(--muted)]" />
                          <span className="text-sm font-semibold text-[var(--text)]">Pilih foto bukti pembayaran (.jpg, .png, .webp)</span>
                        </>
                      )}
                      <span className="mt-1 text-xs text-[var(--muted)]">Maksimal ukuran file: 5MB</span>
                      <input type="file" className="hidden" accept="image/jpeg,image/png,image/webp" onChange={async e => {
                        const file = e.target.files?.[0];
                        if (!file) return;
                        setError('');
                        setProofError('');
                        setProof(null);
                        setProcessingProof(true);
                        try {
                          const outputType = file.type === 'image/png' ? 'image/png' : 'image/jpeg';
                          const compressed = await imageCompression(file, { maxSizeMB: 1, maxWidthOrHeight: 1920, useWebWorker: true, fileType: outputType });
                          const extension = outputType === 'image/png' ? '.png' : '.jpg';
                          const baseName = file.name.replace(/\.[^.]+$/, '') || 'bukti-pembayaran';
                          const normalized = new File([compressed], `${baseName}${extension}`, { type: outputType, lastModified: Date.now() });
                          setProof(normalized);
                        } catch (err) {
                          console.error(err);
                          setProof(null);
                          setError('Foto bukti tidak dapat diproses. Gunakan JPG, PNG, atau WEBP yang valid.');
                        } finally {
                          setProcessingProof(false);
                          e.target.value = '';
                        }
                      }} />
                    </label>
                    {proofError && (
                      <div role="alert" className="mt-2.5 flex items-center gap-1.5 text-xs font-semibold text-red-600 bg-red-50 border border-red-200 p-2.5 rounded-xl animate-in fade-in slide-in-from-top-1">
                        <AlertCircle className="h-4 w-4 shrink-0 text-red-500" />
                        <span>{proofError}</span>
                      </div>
                    )}
                  </div>
                </div>
              )}

              {/* Syarat & Ketentuan (S&K) */}
              <div className="mt-8 rounded-xl border border-[var(--line)] bg-[var(--surface)] p-5 text-xs text-[var(--muted)] space-y-2">
                <div className="flex items-center gap-2 font-bold text-[var(--text)] text-sm">
                  <AlertCircle className="h-4 w-4 text-[var(--gold-dark)]" />
                  <span>Syarat & Ketentuan (S&K) Pembayaran & Sesi Foto</span>
                </div>
                <ul className="list-disc pl-5 space-y-1.5 leading-relaxed">
                  <li><strong>DP Non-Refundable:</strong> Uang Muka (DP) bersifat final dan tidak dapat dikembalikan jika terjadi pembatalan sepihak dari klien.</li>
                  <li><strong>Transaksi Melalui Admin:</strong> Tidak ada transaksi on the spot (di lokasi foto), setiap transaksi melalui admin.</li>
                  <li><strong>Pembatalan di Lokasi:</strong> Apabila fotografer (FG) sudah sampai di lokasi dan klien membatalkan secara sepihak, maka klien wajib melakukan <em>full payment</em> (pelunasan penuh).</li>
                  <li><strong>Biaya Lokasi Foto:</strong> Apabila client request lokasi yang dikenakan pembayaran, maka pembayaran lokasi ditanggung full client (wisudawan/i).</li>
                  <li><strong>Reschedule Jadwal:</strong> Permintaan ubah jadwal foto maksimal H-3 sebelum sesi berlangsung (tergantung ketersediaan slot).</li>
                  <li><strong>Keterlambatan:</strong> Hadir terlambat lebih dari 15 menit akan mengurangi durasi sesi foto tanpa kompensasi penambahan waktu.</li>
                </ul>
              </div>

              {/* Action Buttons */}
              <div className="mt-8 flex flex-wrap gap-3">
                {!booking && <button onClick={() => setStep(2)} disabled={submitting} className="btn-secondary px-6 py-3">Kembali</button>}
                
                {paymentMethod === 'qris' ? (
                  <>
                    {(!booking || (booking.payment_status === 'pending' && timeLeft > 20 && !qrAvailable)) && (
                      <button onClick={createBooking} disabled={submitting || !requestID} className="btn-primary px-6 py-3">
                        {submitting ? <Loader2 className="h-4 w-4 animate-spin" /> : <QrCode className="h-4 w-4" />}
                        {booking ? 'Coba muat QRIS lagi' : 'Buat QRIS & Bayar'}
                      </button>
                    )}
                    {booking && (
                      <button onClick={checkPayment} disabled={submitting} className="btn-secondary px-6 py-3">
                        {submitting && <Loader2 className="h-4 w-4 animate-spin" />}Periksa Pembayaran
                      </button>
                    )}
                    {booking && (
                      <button onClick={() => setPaymentMethod('transfer')} className="btn-secondary px-6 py-3">
                        Ganti ke Transfer / E-Wallet
                      </button>
                    )}
                  </>
                ) : (
                  <button onClick={createBooking} disabled={submitting || processingProof || !requestID || (!!booking && (!proof || booking.payment_status !== 'pending' || booking.status !== 'pending_payment' || timeLeft === 0))} className="btn-primary flex-1 px-6 py-3 disabled:opacity-50">
                    {submitting ? <Loader2 className="h-4 w-4 animate-spin" /> : ''}{booking ? 'Kirim Bukti untuk Verifikasi' : 'Reservasi & Lihat Tujuan Pembayaran'}
                  </button>
                )}

                {booking && timeLeft === 0 && booking.payment_status === 'pending' && (
                  <button onClick={() => setShowNewBooking(true)} className="btn-secondary px-6 py-3">Booking Baru</button>
                )}
              </div>
            </div>
          </div>
        )}

        {step === 4 && booking && (
          <section className="mx-auto max-w-2xl rounded-2xl border border-[var(--line)] bg-[var(--surface)] p-5 text-center shadow-sm sm:p-10">
            <CheckCircle2 className="mx-auto h-10 w-10 sm:h-14 sm:w-14 text-[var(--green)]" />
            <p className="mt-3 text-xs font-bold uppercase tracking-[.2em] text-[var(--gold-dark)]">
              {booking.payment_status === 'verified' ? 'Pembayaran diterima' : 'Booking tercatat'}
            </p>
            <h2 className="mt-1 font-serif text-2xl sm:text-4xl">
              {booking.payment_status === 'verified' ? 'Booking terkonfirmasi' : ['payment_review', 'refunded'].includes(booking.payment_status) ? 'Pembayaran perlu ditinjau' : 'Menunggu verifikasi pembayaran'}
            </h2>
            <p className="mx-auto mt-2 max-w-lg text-xs leading-5 text-[var(--muted)]">
              {booking.payment_status === 'verified' 
                ? (booking.payment_type === 'full' ? 'Pembayaran penuh telah diverifikasi.' : 'DP telah diverifikasi. Sisa pembayaran belum termasuk.')
                : ['payment_review', 'refunded'].includes(booking.payment_status) ? 'Hubungi admin untuk memeriksa jadwal dan status pembayaran. Jangan membayar ulang.'
                : 'Bukti pembayaran berhasil dikirim. Slot ditahan selama pemeriksaan; booking dikonfirmasi setelah admin memverifikasi pembayaran.'}
            </p>
            <div className="my-4 rounded-xl bg-[var(--surface2)] p-4">
              <p className="text-xs uppercase tracking-wider text-[var(--muted)]">Kode booking</p>
              <p className="mt-1 overflow-x-auto whitespace-nowrap font-mono text-base font-bold sm:text-xl">{booking.code}</p>
              <div className="mt-3 grid grid-cols-2 gap-x-4 gap-y-2 text-left text-sm">
                <Detail label="Paket" value={booking.package.name}/>
                <Detail label={booking.payment_status === 'submitted' ? 'Nominal diajukan' : 'Nominal terverifikasi'} value={formatRupiah(booking.payment_status === 'submitted' ? booking.amount_due : (booking.paid_amount || 0))}/>
                <Detail label="Tanggal" value={booking.session_date}/>
                <Detail label="Jam" value={`${booking.session_hour}.00 WITA`}/>
                {(booking.discount_amount || 0) > 0 && (
                  <Detail label="Potongan Promo" value={`-${formatRupiah(booking.discount_amount)}`} />
                )}
                {(booking.bonus_edited_photos || 0) > 0 && (
                  <Detail label="Bonus Kuota Edit" value={`+${booking.bonus_edited_photos} foto`} />
                )}
              </div>
            </div>

            {promoSettings.referral_enabled && (
              <div className="my-5 rounded-2xl border border-[var(--gold)] bg-[var(--gold-glow)] p-5 text-left">
                <div className="flex items-center gap-2">
                  <Gift className="h-5 w-5 text-[var(--gold-dark)] shrink-0" />
                  <h3 className="font-bold text-sm sm:text-base text-[var(--text)]">
                    Ajak Teman Wisudamu & Dapatkan Bonus!
                  </h3>
                </div>
                <p className="mt-1.5 text-xs leading-relaxed text-[var(--muted)]">
                  Bagikan kode booking-mu di bawah ke teman satu kampus/angkatan (maksimal {promoSettings.max_referrals_per_booking} teman). Jika temanmu ambil paket berpromo, kamu dapat <strong>cashback potongan pelunasan</strong>; jika temanmu ambil paket tanpa diskon seperti Gold, kalian berdua sama-sama dapat <strong>bonus extra foto edit</strong>!
                  {booking.payment_status !== 'verified' && (
                    <span className="mt-1 block font-semibold text-amber-800">
                      *Kode referral otomatis aktif segera setelah pembayaranmu terverifikasi.
                    </span>
                  )}
                </p>
                <div className="mt-3 flex flex-col sm:flex-row gap-2">
                  <button
                    type="button"
                    onClick={() => copyToClipboard(booking.code)}
                    className="btn-secondary flex-1 px-4 py-2.5 text-xs"
                  >
                    {copiedText === booking.code ? <><Check className="h-3.5 w-3.5 text-emerald-600" /> Kode Tersalin!</> : <><Copy className="h-3.5 w-3.5" /> Salin Kode: {booking.code}</>}
                  </button>
                  <a
                    target="_blank"
                    rel="noreferrer"
                    href={`https://wa.me/?text=${encodeURIComponent(
                      `Eh aku udah booking foto wisuda di Kleiora.grads! Pakai kode referral-ku *${booking.code}* pas isi form booking ya biar kita sama-sama dapat diskon / bonus extra foto edit 😍🎓\n\nKlik langsung di sini: ${typeof window !== 'undefined' ? window.location.origin : 'https://kleioragrads.com'}/booking?ref=${booking.code}`
                    )}`}
                    className="btn-primary flex-1 px-4 py-2.5 text-xs"
                  >
                    <Share2 className="h-3.5 w-3.5" /> Bagikan ke WhatsApp Teman
                  </a>
                </div>
              </div>
            )}

            <div className="flex flex-wrap justify-center gap-2">
              <a className="btn-secondary px-4 py-2 text-sm" target="_blank" rel="noreferrer" href={`https://wa.me/6285752528300?text=${encodeURIComponent(`Halo Admin Kleiora.grads, saya ingin mengonfirmasi booking ${booking.code}.`)}`}>Hubungi Admin</a>
              <Link className="btn-secondary px-4 py-2 text-sm" href="/">Kembali ke Beranda</Link>
            </div>
          </section>
        )}
      </main>
      <SiteFooter />
      <ConfirmDialog open={showNewBooking} danger={false} title="Buat booking baru?" description="Reservasi sebelumnya tetap tercatat. Lanjutkan hanya jika pembayaran sebelumnya belum dibayar dan sudah kedaluwarsa." confirmLabel="Booking baru" onConfirm={startNewBooking} onCancel={() => setShowNewBooking(false)} />
      <style jsx global>{`.field{width:100%;border:1px solid var(--line);border-radius:.75rem;background:var(--bg);padding:.8rem .9rem;font-size:.875rem;outline:none;transition:border-color .15s,box-shadow .15s}.field:focus{border-color:var(--gold);box-shadow:0 0 0 3px var(--gold-glow)}.field[aria-invalid="true"]{border-color:#ef4444 !important;background:#fffafa !important;box-shadow:0 0 0 1px #ef4444 !important}.field:disabled{opacity:.6}`}</style>
    </div>
  );
}

function Field({ label, children, error, hint }: { label: React.ReactNode; children: React.ReactNode; error?: string; hint?: React.ReactNode }) {
  return (
    <div className="block">
      <label className="mb-2 block text-sm font-bold text-gray-800">{label}</label>
      {children}
      {error && (
        <div role="alert" className="mt-1.5 flex items-center gap-1.5 text-xs font-semibold text-red-600 animate-in fade-in slide-in-from-top-1">
          <AlertCircle className="h-3.5 w-3.5 shrink-0 text-red-500" />
          <span>{error}</span>
        </div>
      )}
      {hint && (
        <p className="mt-1 text-[11px] text-[var(--muted)]">{hint}</p>
      )}
    </div>
  );
}
function Detail({ label, value }: { label: string; value: string }) { return <div><span className="block text-xs text-[var(--muted)]">{label}</span><strong>{value}</strong></div>; }

export default function BookingPage() {
  return <Suspense fallback={<div className="flex min-h-screen items-center justify-center"><Clock className="h-6 w-6 animate-pulse" /></div>}><BookingFlow /></Suspense>;
}

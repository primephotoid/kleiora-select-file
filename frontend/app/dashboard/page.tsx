'use client';

import { FormEvent, useEffect, useMemo, useRef, useState } from 'react';
import Link from 'next/link';
import Image from 'next/image';
import { useRouter } from 'next/navigation';
import {
  CalendarDays, Check, CheckCircle2, Clock3, Copy, ExternalLink, ImageIcon,
  Images, Loader2, LogOut, MapPin, MessageCircle, Plus, ReceiptText, RotateCcw, Search,
  ShieldCheck, Trash, UserRound, WalletCards, X, PackageIcon, Edit2, UploadCloud, ChevronLeft, ChevronRight, Gift, Sparkles
} from 'lucide-react';
import { API_BASE_URL, apiRequest, BookingItem, formatRupiah, getImageUrl, PackageItem, PromoSettings, PortfolioItem, ReviewItem, uploadPackageImage, uploadPortfolioImage, getAnalyticsSummary, AnalyticsSummary, reorderPackages } from '@/lib/api';
import { ConfirmDialog } from '@/components/ConfirmDialog';
import { ToastContainer, ToastMessage } from '@/components/Toast';
import { useBodyScrollLock } from '@/lib/useBodyScrollLock';
import { ImageCropper } from '@/components/ImageCropper';
import { VideoTrimmer } from '@/components/VideoTrimmer';
import { DailyTrafficChart } from '@/components/DailyTrafficChart';
import { POPULAR_CAMPUSES } from '@/components/CampusAutocomplete';
import imageCompression from 'browser-image-compression';

function formatGalleryTitle(booking: Pick<BookingItem, 'campus_name' | 'full_name'>): string {
  const rawCampus = (booking.campus_name || '').trim();
  if (!rawCampus) {
    return booking.full_name ? `Wisuda — ${booking.full_name}` : 'Wisuda';
  }
  const parenMatch = rawCampus.match(/\(([^)]+)\)\s*$/);
  if (parenMatch && parenMatch[1].trim()) {
    return `Wisuda ${parenMatch[1].trim()}`;
  }
  const lower = rawCampus.toLowerCase();
  const matched = POPULAR_CAMPUSES.find(
    c => c.name.toLowerCase() === lower || (c.short && c.short.toLowerCase() === lower)
  );
  if (matched?.short) {
    return `Wisuda ${matched.short}`;
  }
  return `Wisuda ${rawCampus}`;
}

interface GalleryItem {
  id: number; slug: string; title: string; client_name: string; max_selection: number;
  status: string; booking_id?: number; drive_folder_id?: string;
  photos?: { drive_file_id: string; file_name: string }[];
  selection?: { total_selected: number; selected_files?: string; client_notes?: string };
}

type DashboardTab = 'bookings' | 'galleries' | 'packages' | 'promos' | 'portfolios' | 'reviews' | 'analytics';
type BookingFilter = 'all' | 'needs_action' | 'confirmed' | 'completed';
type BookingSort = 'created_at' | 'session_date' | 'full_name' | 'code' | 'amount_due';
interface BookingMeta { page: number; per_page: number; total: number; total_pages: number }
interface BookingSummary { total: number; needs_action: number; confirmed: number; completed: number }
interface ConfirmationRequest { title: string; description: string; confirmLabel?: string; resolve: (confirmed: boolean) => void }

const emptyGalleryForm = { title: '', drive_url: '', client_name: '', client_email: '', booking_id: '', max_selection: 0 };
const emptyPackageForm: PackageItem = { id: 0, code: '', name: '', description: '', price: 0, price_out_of_town: 0, promo_enabled: false, promo_discount: 0, referral_cashback: 0, referral_extra_photos: 0, duration_hours: 1, duration_label: '', location_count: 1, edited_photos: 20, includes_print: '', includes_teaser: false, image_path: '', is_active: true, sort_order: 0 };
const defaultPromoForm: PromoSettings = { early_bird_enabled: true, early_bird_min_days: 14, referral_enabled: true, max_referrals_per_booking: 3, require_social_follow: true, instagram_username: 'kleiora.grads', tiktok_username: 'kleiora.grads' };
const emptyPortfolioForm = { id: 0, title: '', image_path: '', is_active: true, sort_order: 0 };

export default function DashboardPage() {
  const router = useRouter();
  const [bookings, setBookings] = useState<BookingItem[]>([]);
  const [galleries, setGalleries] = useState<GalleryItem[]>([]);
  const [packages, setPackages] = useState<PackageItem[]>([]);
  const [portfolios, setPortfolios] = useState<PortfolioItem[]>([]);
  const [reviews, setReviews] = useState<ReviewItem[]>([]);
  const [analytics, setAnalytics] = useState<AnalyticsSummary | null>(null);
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [processing, setProcessing] = useState('');
  const [proofVersions, setProofVersions] = useState<Record<string, string>>({});
  const [paymentProofPreview, setPaymentProofPreview] = useState<{ code: string; url: string } | null>(null);
  const [creating, setCreating] = useState(false);
  const [error, setError] = useState('');
  const [toasts, setToasts] = useState<ToastMessage[]>([]);

  const addToast = (type: 'success' | 'error' | 'info', message: string) => {
    setToasts(prev => [...prev, { id: Math.random().toString(36).substring(2, 9), type, message }]);
  };
  const removeToast = (id: string) => setToasts(prev => prev.filter(t => t.id !== id));
  const [tab, setTab] = useState<DashboardTab>('bookings');
  const [filter, setFilter] = useState<BookingFilter>('all');
  const [search, setSearch] = useState('');
  const [debouncedSearch, setDebouncedSearch] = useState('');
  const [bookingPage, setBookingPage] = useState(1);
  const [bookingPerPage, setBookingPerPage] = useState(10);
  const [bookingSort, setBookingSort] = useState<BookingSort>('created_at');
  const [bookingSortDirection, setBookingSortDirection] = useState<'asc' | 'desc'>('desc');
  const [bookingMeta, setBookingMeta] = useState<BookingMeta>({ page: 1, per_page: 10, total: 0, total_pages: 0 });
  const [bookingSummary, setBookingSummary] = useState<BookingSummary>({ total: 0, needs_action: 0, confirmed: 0, completed: 0 });
  const bookingQueryReady = useRef(false);
  const [showCreate, setShowCreate] = useState(false);
  const [showCreatePackage, setShowCreatePackage] = useState(false);
  const [copied, setCopied] = useState('');
  const [adminName, setAdminName] = useState('Admin');
  const [form, setForm] = useState(emptyGalleryForm);
  const [pkgForm, setPkgForm] = useState<PackageItem>(emptyPackageForm as PackageItem);
  const [promoForm, setPromoForm] = useState<PromoSettings>(defaultPromoForm);
  const [savingPromo, setSavingPromo] = useState(false);
  const [portfolioForm, setPortfolioForm] = useState<PortfolioItem>(emptyPortfolioForm as PortfolioItem);
  const [showCreatePortfolio, setShowCreatePortfolio] = useState(false);
  const [rescheduleTarget, setRescheduleTarget] = useState<BookingItem | null>(null);
  const [confirmation, setConfirmation] = useState<ConfirmationRequest | null>(null);
  const [headerVisible, setHeaderVisible] = useState(true);
  const lastScrollY = useRef(0);

  useBodyScrollLock(Boolean(showCreate || showCreatePackage || showCreatePortfolio || paymentProofPreview || rescheduleTarget));

  useEffect(() => {
    const handleScroll = () => {
      const current = window.scrollY;
      // Selalu tampilkan header ketika dekat bagian atas halaman
      if (current < 10) { setHeaderVisible(true); lastScrollY.current = current; return; }
      setHeaderVisible(current < lastScrollY.current);
      lastScrollY.current = current;
    };
    window.addEventListener('scroll', handleScroll, { passive: true });
    return () => window.removeEventListener('scroll', handleScroll);
  }, []);

  function askConfirmation(options: Omit<ConfirmationRequest, 'resolve'>) {
    return new Promise<boolean>(resolve => setConfirmation({ ...options, resolve }));
  }

  function resolveConfirmation(confirmed: boolean) {
    const current = confirmation;
    setConfirmation(null);
    current?.resolve(confirmed);
  }

  function authHeaders() {
    const token = localStorage.getItem('kleiora_token');
    return token ? { Authorization: `Bearer ${token}` } : {};
  }

  function bookingQuery() {
    const params = new URLSearchParams({
      page: String(bookingPage), per_page: String(bookingPerPage), filter,
      sort_by: bookingSort, sort_dir: bookingSortDirection,
    });
    if (debouncedSearch) params.set('search', debouncedSearch);
    return params.toString();
  }

  function applyBookingData(data: { bookings: BookingItem[]; meta: BookingMeta; summary: BookingSummary }) {
    setBookings(data.bookings);
    setBookingMeta(data.meta);
    setBookingSummary(data.summary);
    if (data.meta.total_pages > 0 && bookingPage > data.meta.total_pages) setBookingPage(data.meta.total_pages);
  }

  const upcomingReminders = useMemo(() => {
    if (!bookings) return [];
    const today = new Date();
    const tomorrow = new Date(today);
    tomorrow.setDate(tomorrow.getDate() + 1);

    const pad = (n: number) => String(n).padStart(2, '0');
    const todayStr = `${today.getFullYear()}-${pad(today.getMonth() + 1)}-${pad(today.getDate())}`;
    const tomorrowStr = `${tomorrow.getFullYear()}-${pad(tomorrow.getMonth() + 1)}-${pad(tomorrow.getDate())}`;

    return bookings.filter(b => 
      b.status !== 'cancelled' && (b.session_date === tomorrowStr || b.session_date === todayStr)
    );
  }, [bookings]);

  async function loadBookings(background = true) {
    if (background) setRefreshing(true);
    setError('');
    try {
      const data = await apiRequest<{ bookings: BookingItem[]; meta: BookingMeta; summary: BookingSummary }>(`/studio/bookings?${bookingQuery()}`, { headers: authHeaders() });
      applyBookingData(data);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Data booking gagal dimuat.');
    } finally {
      setRefreshing(false);
    }
  }

  async function load(background = false) {
    background ? setRefreshing(true) : setLoading(true);
    setError('');
    try {
      const [bookingData, galleryData, packageData, portfolioData, reviewData, analyticsData, promoData] = await Promise.all([
        apiRequest<{ bookings: BookingItem[]; meta: BookingMeta; summary: BookingSummary }>(`/studio/bookings?${bookingQuery()}`, { headers: authHeaders() }),
        apiRequest<{ galleries: GalleryItem[] }>('/studio/galleries', { headers: authHeaders() }),
        apiRequest<{ packages: PackageItem[] }>('/studio/packages', { headers: authHeaders() }),
        apiRequest<{ portfolios: PortfolioItem[] }>('/studio/portfolios', { headers: authHeaders() }),
        apiRequest<{ reviews: ReviewItem[] }>('/studio/reviews', { headers: authHeaders() }),
        getAnalyticsSummary(localStorage.getItem('kleiora_token') || ''),
        apiRequest<PromoSettings>('/studio/promo-settings', { headers: authHeaders() }).catch(() => defaultPromoForm),
      ]);
      applyBookingData(bookingData);
      setGalleries(galleryData.galleries);
      setPackages(packageData.packages);
      setPortfolios(portfolioData.portfolios);
      setReviews(reviewData.reviews);
      setAnalytics(analyticsData);
      setPromoForm(promoData);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Data studio gagal dimuat.');
    } finally {
      setLoading(false);
      setRefreshing(false);
    }
  }

  useEffect(() => {
    const savedUser = localStorage.getItem('kleiora_user');
    if (savedUser) {
      try { setAdminName(JSON.parse(savedUser).full_name || 'Admin'); } catch { /* abaikan data lama */ }
    }
    load();
  }, []); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    const token = localStorage.getItem('kleiora_token');
    if (!token) return;

    const sseUrl = `${API_BASE_URL}/studio/events?token=${encodeURIComponent(token)}`;
    let eventSource: EventSource | null = null;

    try {
      eventSource = new EventSource(sseUrl);

      eventSource.addEventListener('update', () => {
        loadBookings(true);
      });
    } catch {
      /* abaikan error koneksi sse */
    }

    const autoRefreshTimer = setInterval(() => {
      loadBookings(true);
    }, 20000);

    return () => {
      if (eventSource) {
        eventSource.close();
      }
      clearInterval(autoRefreshTimer);
    };
  }, []); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    const timer = window.setTimeout(() => {
      setBookingPage(1);
      setDebouncedSearch(search.trim());
    }, 350);
    return () => window.clearTimeout(timer);
  }, [search]);

  useEffect(() => {
    if (!bookingQueryReady.current) {
      bookingQueryReady.current = true;
      return;
    }
    loadBookings(true);
  }, [bookingPage, bookingPerPage, debouncedSearch, filter, bookingSort, bookingSortDirection]); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    return () => {
      if (paymentProofPreview?.url) URL.revokeObjectURL(paymentProofPreview.url);
    };
  }, [paymentProofPreview]);

  const isGalleryActive = (g: GalleryItem) => g.status === 'active' && (!g.selection || !g.selection.total_selected);
  const isGalleryVisible = (g: GalleryItem) => g.status !== 'archived';

  const stats = useMemo(() => {
    return {
      total: bookingSummary.total,
      needsAction: bookingSummary.needs_action,
      confirmed: bookingSummary.confirmed,
      completed: bookingSummary.completed,
      activeGalleries: galleries.filter(isGalleryActive).length,
    };
  }, [bookingSummary, galleries]);

  async function verify(code: string) {
    setProcessing(code); setError('');
    try {
      const proofVersion = proofVersions[code];
      if (!proofVersion) throw new Error('Buka bukti pembayaran terbaru sebelum melakukan verifikasi.');
      await apiRequest(`/studio/bookings/${code}/verify-payment`, { method: 'PATCH', headers: { ...authHeaders(), 'X-Payment-Proof-Version': proofVersion } });
      setProofVersions(current => { const next = { ...current }; delete next[code]; return next; });
      addToast('success', `Pembayaran booking ${code} berhasil diverifikasi!`);
      await loadBookings(true);
    } catch (err) {
      const msg = err instanceof Error ? err.message : 'Verifikasi gagal.';
      setError(msg);
      addToast('error', msg);
    }
    finally { setProcessing(''); }
  }

  async function viewProof(code: string) {
    setProcessing(`proof-${code}`); setError('');
    try {
      const response = await fetch(`${API_BASE_URL}/studio/bookings/${code}/payment-proof`, { credentials: 'include', headers: authHeaders() });
      if (!response.ok) throw new Error('Bukti pembayaran tidak dapat dibuka.');
      const proofVersion = response.headers.get('X-Payment-Proof-Version');
      if (!proofVersion) throw new Error('Versi bukti pembayaran tidak tersedia. Muat ulang data dan coba lagi.');
      setProofVersions(current => ({ ...current, [code]: proofVersion }));
      const url = URL.createObjectURL(await response.blob());
      setPaymentProofPreview({ code, url });
    } catch (err) {
      const msg = err instanceof Error ? err.message : 'Bukti pembayaran tidak dapat dibuka.';
      setError(msg);
      addToast('error', msg);
    }
    finally { setProcessing(''); }
  }

  async function createGallery(event: FormEvent) {
    event.preventDefault(); setError(''); setCreating(true);
    try {
      const payload = { ...form, booking_id: form.booking_id ? Number(form.booking_id) : undefined };
      await apiRequest('/studio/galleries', { method: 'POST', headers: authHeaders(), body: JSON.stringify(payload) });
      setShowCreate(false); setForm(emptyGalleryForm); await load(true); setTab('galleries');
      addToast('success', 'Galeri baru berhasil dibuat!');
    } catch (err) {
      const msg = err instanceof Error ? err.message : 'Galeri gagal dibuat.';
      setError(msg);
      addToast('error', msg);
    }
    finally { setCreating(false); }
  }

  async function deleteGallery(id: number) {
    if (!await askConfirmation({ title: 'Hapus galeri?', description: 'Galeri beserta seluruh data pilihan foto klien akan dihapus permanen.', confirmLabel: 'Hapus galeri' })) return;
    setRefreshing(true); setError('');
    try {
      await apiRequest(`/studio/galleries/${id}`, { method: 'DELETE', headers: authHeaders() });
      await load(true);
      addToast('success', 'Galeri berhasil dihapus.');
    } catch (err) {
      const msg = err instanceof Error ? err.message : 'Galeri gagal dihapus.';
      setError(msg);
      addToast('error', msg);
      setRefreshing(false);
    }
  }

  async function sendGallery(item: BookingItem) {
    if (!item.gallery?.slug) return;
    const whatsapp = item.whatsapp.replace(/[^0-9]/g, '').replace(/^0/, '62');
    const galleryURL = `${window.location.origin}/g/${item.gallery.slug}`;
    const driveSection = item.gallery.drive_folder_id
      ? `\n\n● Akses Foto Mentah & Hasil Edit:\nKakak juga bisa melihat dan mendownload semua foto mentah dan foto yang sudah diedit nanti melalui folder Google Drive ini:\n● https://drive.google.com/drive/folders/${item.gallery.drive_folder_id}\n\n● Penting: File di link Google Drive dapat diakses selama 6 bulan. Apabila lebih dari 6 bulan file sudah tidak ada, maka hal tersebut sudah diluar tanggung jawab Kleiora.grads.`
      : '';
    const message = `Halo kak ${item.full_name}, terima kasih atas sesinya bersama Kleiora.grads!\n\nGaleri foto kakak sudah siap nih. Silakan klik link di bawah ini untuk melihat dan memilih foto mana saja yang ingin diedit sesuai kuota paket:\n\n● ${galleryURL}${driveSection}\n\nJika ada kesulitan saat memilih, jangan ragu untuk bertanya ya kak!`;
    window.open(`https://wa.me/${whatsapp}?text=${encodeURIComponent(message)}`, '_blank');

    try {
      await apiRequest(`/studio/galleries/${encodeURIComponent(item.gallery.slug)}/mark-sent`, {
        method: 'PATCH',
        headers: authHeaders(),
      });
      const nowIso = new Date().toISOString();
      setBookings(prev => prev.map(b => {
        if (b.id === item.id && b.gallery) {
          return {
            ...b,
            gallery: { ...b.gallery, status: 'active', gallery_sent_at: nowIso }
          };
        }
        return b;
      }));
      setGalleries(prev => prev.map(g => g.slug === item.gallery?.slug ? { ...g, status: 'active', gallery_sent_at: nowIso } : g));
      addToast('info', 'Status galeri diperbarui menjadi terkirim.');
    } catch (err) {
      console.error('Failed to mark gallery sent:', err);
    }
  }

  async function reopenGallery(slug: string) {
    try {
      await apiRequest(`/studio/galleries/${encodeURIComponent(slug)}/mark-sent`, {
        method: 'PATCH',
        headers: authHeaders(),
      });
      const nowIso = new Date().toISOString();
      setGalleries(prev => prev.map(g => g.slug === slug ? { ...g, status: 'active', gallery_sent_at: nowIso } : g));
      setBookings(prev => prev.map(b => b.gallery?.slug === slug ? { ...b, gallery: { ...b.gallery, status: 'active', gallery_sent_at: nowIso } } : b));
      addToast('info', 'Akses galeri dibuka kembali.');
    } catch (err) {
      console.error('Failed to reopen gallery access:', err);
    }
  }

  async function togglePackagePromo(pkg: PackageItem) {
    const nextEnabled = !Boolean(pkg.promo_enabled);
    const updatedPkg: PackageItem = { ...pkg, promo_enabled: nextEnabled };
    setPackages(prev => prev.map(p => (p.id === pkg.id ? updatedPkg : p)));
    setProcessing(`promo-${pkg.id}`);
    try {
      await apiRequest(`/studio/packages/${pkg.id}`, {
        method: 'PUT',
        headers: authHeaders(),
        body: JSON.stringify(updatedPkg),
      });
      addToast('success', `Promo ${pkg.name} ${nextEnabled ? 'diaktifkan (ON)' : 'dinonaktifkan (OFF)'}.`);
    } catch (err) {
      setPackages(prev => prev.map(p => (p.id === pkg.id ? pkg : p)));
      addToast('error', err instanceof Error ? err.message : 'Gagal mengubah status promo paket.');
    } finally {
      setProcessing('');
    }
  }

  async function savePromoSettings(event: FormEvent) {
    event.preventDefault();
    setSavingPromo(true);
    setError('');
    try {
      const updated = await apiRequest<PromoSettings>('/studio/promo-settings', {
        method: 'PUT',
        headers: authHeaders(),
        body: JSON.stringify(promoForm),
      });
      setPromoForm(updated);
      addToast('success', 'Pengaturan promo & sosial media berhasil disimpan.');
    } catch (err) {
      const msg = err instanceof Error ? err.message : 'Gagal menyimpan pengaturan promo.';
      setError(msg);
      addToast('error', msg);
    } finally {
      setSavingPromo(false);
    }
  }

  async function savePackage(event: FormEvent) {
    event.preventDefault(); setError(''); setCreating(true);
    try {
      if (pkgForm.id) {
        await apiRequest(`/studio/packages/${pkgForm.id}`, { method: 'PUT', headers: authHeaders(), body: JSON.stringify(pkgForm) });
        addToast('success', 'Paket berhasil diperbarui.');
      } else {
        await apiRequest('/studio/packages', { method: 'POST', headers: authHeaders(), body: JSON.stringify(pkgForm) });
        addToast('success', 'Paket baru berhasil dibuat.');
      }
      setShowCreatePackage(false); setPkgForm(emptyPackageForm); await load(true); setTab('packages');
    } catch (err) {
      const msg = err instanceof Error ? err.message : 'Paket gagal disimpan.';
      setError(msg);
      addToast('error', msg);
    }
    finally {
      setCreating(false);
    }
  }

  const movePackage = async (index: number, direction: 'left' | 'right') => {
    if (direction === 'left' && index === 0) return;
    if (direction === 'right' && index === packages.length - 1) return;

    const newPackages = [...packages];
    const targetIndex = direction === 'left' ? index - 1 : index + 1;
    
    const temp = newPackages[index];
    newPackages[index] = newPackages[targetIndex];
    newPackages[targetIndex] = temp;

    const payload = newPackages.map((pkg, i) => ({
      id: pkg.id,
      sort_order: i
    }));

    setPackages(newPackages); // optimistic

    try {
      await reorderPackages(payload, localStorage.getItem('kleiora_token') || '');
    } catch (err) {
      const msg = err instanceof Error ? err.message : 'Gagal menyimpan urutan paket.';
      setError(msg);
      addToast('error', msg);
      load(false);
    }
  };

  async function deletePackage(id: number) {
    if (!await askConfirmation({ title: 'Hapus paket?', description: 'Paket akan dihapus dari dashboard dan tidak lagi tersedia untuk booking baru.', confirmLabel: 'Hapus paket' })) return;
    setRefreshing(true); setError('');
    try {
      await apiRequest(`/studio/packages/${id}`, { method: 'DELETE', headers: authHeaders() });
      await load(true);
      addToast('success', 'Paket berhasil dihapus.');
    } catch (err) {
      const msg = err instanceof Error ? err.message : 'Paket gagal dihapus.';
      setError(msg);
      addToast('error', msg);
      setRefreshing(false);
    }
  }

  async function savePortfolio(event: FormEvent) {
    event.preventDefault();
    setCreating(true); setError('');
    try {
      if (portfolioForm.id) {
        await apiRequest(`/studio/portfolios/${portfolioForm.id}`, { method: 'PUT', headers: authHeaders(), body: JSON.stringify(portfolioForm) });
        addToast('success', 'Portofolio berhasil diperbarui.');
      } else {
        const paths = portfolioForm.image_path.split(',');
        for (const p of paths) {
          if (!p.trim()) continue;
          await apiRequest('/studio/portfolios', { method: 'POST', headers: authHeaders(), body: JSON.stringify({...portfolioForm, image_path: p.trim()}) });
        }
        addToast('success', 'Portofolio baru berhasil ditambahkan.');
      }
      setShowCreatePortfolio(false); setPortfolioForm(emptyPortfolioForm); await load(true); setTab('portfolios');
    } catch (err) {
      const msg = err instanceof Error ? err.message : 'Portfolio gagal disimpan.';
      setError(msg);
      addToast('error', msg);
    }
    finally { setCreating(false); }
  }

  async function deletePortfolio(id: number) {
    if (!await askConfirmation({ title: 'Hapus foto portofolio?', description: 'Foto ini akan dihapus dari portofolio dan tidak lagi tampil di halaman publik.', confirmLabel: 'Hapus foto' })) return;
    setRefreshing(true); setError('');
    try {
      await apiRequest(`/studio/portfolios/${id}`, { method: 'DELETE', headers: authHeaders() });
      await load(true);
      addToast('success', 'Foto portofolio berhasil dihapus.');
    } catch (err) {
      const msg = err instanceof Error ? err.message : 'Portfolio gagal dihapus.';
      setError(msg);
      addToast('error', msg);
      setRefreshing(false);
    }
  }

  async function toggleReviewApproval(id: number) {
    setRefreshing(true); setError('');
    try {
      await apiRequest(`/studio/reviews/${id}/approve`, { method: 'PATCH', headers: authHeaders() });
      await load(true);
      addToast('success', 'Status persetujuan ulasan berhasil diperbarui.');
    } catch (err) {
      const msg = err instanceof Error ? err.message : 'Gagal memperbarui ulasan.';
      setError(msg);
      addToast('error', msg);
      setRefreshing(false);
    }
  }

  async function deleteReview(id: number) {
    if (!await askConfirmation({ title: 'Hapus ulasan?', description: 'Ulasan ini akan dihapus permanen dan tidak lagi tampil di halaman publik.', confirmLabel: 'Hapus ulasan' })) return;
    setRefreshing(true); setError('');
    try {
      await apiRequest(`/studio/reviews/${id}`, { method: 'DELETE', headers: authHeaders() });
      await load(true);
      addToast('success', 'Ulasan berhasil dihapus.');
    } catch (err) {
      const msg = err instanceof Error ? err.message : 'Gagal menghapus ulasan.';
      setError(msg);
      addToast('error', msg);
      setRefreshing(false);
    }
  }

  async function deleteBooking(code: string) {
    if (!await askConfirmation({ title: 'Hapus booking?', description: `Booking ${code} beserta galeri yang terhubung akan dihapus permanen.`, confirmLabel: 'Hapus booking' })) return;
    setRefreshing(true); setError('');
    try {
      await apiRequest(`/studio/bookings/${code}`, { method: 'DELETE', headers: authHeaders() });
      await loadBookings(true);
      addToast('success', `Booking ${code} berhasil dihapus.`);
    } catch (err) {
      const msg = err instanceof Error ? err.message : 'Booking gagal dihapus.';
      setError(msg);
      addToast('error', msg);
      setRefreshing(false);
    }
  }

  async function markComplete(code: string) {
    setProcessing(code); setError('');
    try {
      await apiRequest(`/studio/bookings/${code}/complete`, { method: 'PATCH', headers: authHeaders() });
      await load(true);
      addToast('success', `Booking ${code} ditandai selesai.`);
    } catch (err) {
      const msg = err instanceof Error ? err.message : 'Gagal memperbarui status booking.';
      setError(msg);
      addToast('error', msg);
    }
    finally { setProcessing(''); }
  }

  async function handleReschedule(newDate: string, newHour: string, newLocation: string, notifyWa: boolean) {
    if (!rescheduleTarget) return;
    const target = rescheduleTarget;
    setProcessing(`reschedule-${target.code}`);
    try {
      await apiRequest<{ message: string; booking: BookingItem }>(`/studio/bookings/${target.code}/reschedule`, {
        method: 'PATCH',
        headers: authHeaders(),
        body: JSON.stringify({
          session_date: newDate,
          session_hour: newHour,
          session_location: newLocation,
        }),
      });
      addToast('success', `Jadwal sesi foto ${target.full_name} (${target.code}) berhasil diubah!`);
      setRescheduleTarget(null);
      await loadBookings(true);

      if (notifyWa) {
        const whatsapp = target.whatsapp.replace(/[^0-9]/g, '').replace(/^0/, '62');
        const formattedDate = new Date(`${newDate}T00:00:00`).toLocaleDateString('id-ID', { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' });
        const message = `Halo kak *${target.full_name}*, jadwal sesi foto wisuda kakak bersama Kleiora.grads (*Kode: ${target.code}*) telah berhasil kami perbarui:\n\n*Jadwal Baru Sesi Foto:*\n● Hari/Tanggal: ${formattedDate}\n● Waktu: ${newHour}.00 WITA\n● Lokasi: ${newLocation}\n● Paket: ${target.package?.name || 'Paket Foto'}\n\nMohon pastikan hadir 10–15 menit sebelum waktu sesi dimulai ya kak. Sampai jumpa di lokasi! ✨`;
        window.open(`https://wa.me/${whatsapp}?text=${encodeURIComponent(message)}`, '_blank');
      }
    } catch (err) {
      const msg = err instanceof Error ? err.message : 'Gagal memperbarui jadwal booking.';
      setError(msg);
      addToast('error', msg);
      throw err;
    } finally {
      setProcessing('');
    }
  }

  async function logout() {
    try { await apiRequest('/auth/logout', { method: 'POST' }); } catch { /* tetap bersihkan sesi lokal */ }
    localStorage.removeItem('kleiora_token'); localStorage.removeItem('kleiora_user'); router.replace('/studio/login'); router.refresh();
  }

  async function copyLink(slug: string) {
    await navigator.clipboard.writeText(`${window.location.origin}/g/${slug}`);
    setCopied(slug); setTimeout(() => setCopied(''), 1800);
    addToast('info', 'Link galeri berhasil disalin!');
  }

  return (
    <div className="min-h-screen bg-[#f7f6f2]">
      <ToastContainer toasts={toasts} onDismiss={removeToast} />
      <header className={`sticky top-0 z-30 border-b border-[var(--line)] bg-white/90 backdrop-blur-xl transition-transform duration-300 ${headerVisible ? 'translate-y-0' : '-translate-y-full'}`}>
        <div className="mx-auto flex h-20 max-w-7xl items-center justify-between px-5 sm:px-8">
          <Link href="/" aria-label="Kleiora Grads — Beranda" className="flex items-center gap-2"><Image src="/brand/kleiora-mark-hd.png" alt="" width={1324} height={845} priority className="h-9 w-auto" /><span className="font-serif text-xl font-semibold sm:text-2xl">Kleiora<span className="text-[#a54f3b]">.grads</span></span></Link>
          <div className="flex items-center gap-3">
            <div className="hidden text-right sm:block"><p className="text-xs font-bold">Admin Kleiora.grads</p><p className="text-[10px] text-[var(--muted)]">Administrator studio</p></div>
            <button onClick={logout} className="btn-secondary px-4 py-2.5 text-xs"><LogOut className="h-4 w-4" />Keluar</button>
          </div>
        </div>
      </header>

      <main className="mx-auto max-w-7xl px-5 py-8 sm:px-8 sm:py-12">
        <section className="flex flex-col justify-between gap-6 sm:flex-row sm:items-end">
          <div><p className="text-xs font-bold uppercase tracking-[.2em] text-[var(--gold-dark)]">Dashboard studio</p><h1 className="mt-2 font-serif text-4xl font-medium sm:text-5xl">Selamat bekerja, Admin Kleiora.grads</h1><p className="mt-3 max-w-xl text-sm text-[var(--muted)]">Pantau booking, periksa pembayaran, lalu bagikan galeri foto kepada klien.</p></div>
          <div className="flex gap-2 w-full sm:w-auto flex-col sm:flex-row">
            <Link href="/dashboard/schedule" className="btn-secondary w-full px-5 py-3.5 text-sm sm:w-auto border-amber-300 bg-amber-50 text-amber-900 hover:bg-amber-100 font-bold inline-flex items-center justify-center gap-2">
              <CalendarDays className="h-4 w-4 text-amber-700" />
              Jadwal Sesi Harian
            </Link>
            <button onClick={() => { setPortfolioForm(emptyPortfolioForm); setShowCreatePortfolio(true); }} className="btn-secondary w-full px-6 py-3.5 text-sm sm:w-auto"><Plus className="h-4 w-4" />Buat Portofolio</button>
            <button onClick={() => { setPkgForm(emptyPackageForm); setShowCreatePackage(true); }} className="btn-secondary w-full px-6 py-3.5 text-sm sm:w-auto"><Plus className="h-4 w-4" />Buat Paket</button>
            <button onClick={() => setShowCreate(true)} className="btn-primary w-full px-6 py-3.5 text-sm sm:w-auto"><Plus className="h-4 w-4" />Buat Galeri</button>
          </div>
        </section>

        <section className="mt-8 grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-5">
          <Stat icon={<ReceiptText />} label="Total booking" value={stats.total} />
          <Stat icon={<Clock3 />} label="Perlu diperiksa" value={stats.needsAction} emphasis={stats.needsAction > 0} />
          <Stat icon={<ShieldCheck />} label="Terverifikasi" value={stats.confirmed} />
          <Stat icon={<CheckCircle2 />} label="Selesai" value={stats.completed} />
          <Stat icon={<Images />} label="Galeri aktif" value={stats.activeGalleries} />
        </section>

        <div className="mt-8 flex gap-1 rounded-2xl border border-[var(--line)] bg-white p-1.5 sm:w-fit flex-wrap">
          <TabButton active={tab === 'bookings'} onClick={() => setTab('bookings')} icon={<ReceiptText />} label={`Booking (${bookingSummary.total})`} />
          <Link href="/dashboard/schedule" className="flex flex-1 items-center justify-center gap-2 rounded-xl px-4 py-2.5 text-xs font-bold sm:flex-none text-[var(--muted)] hover:bg-[var(--surface2)] hover:text-amber-900 transition">
            <CalendarDays className="h-4 w-4 text-amber-700" />
            Jadwal Harian
          </Link>
          <TabButton active={tab === 'galleries'} onClick={() => setTab('galleries')} icon={<Images />} label={`Galeri (${galleries.filter(isGalleryVisible).length})`} />
          <TabButton active={tab === 'packages'} onClick={() => setTab('packages')} icon={<PackageIcon />} label={`Paket (${packages.length})`} />
          <TabButton active={tab === 'promos'} onClick={() => setTab('promos')} icon={<Gift />} label="Promo & Sosmed" />
          <TabButton active={tab === 'portfolios'} onClick={() => setTab('portfolios')} icon={<Images />} label={`Portofolio (${portfolios.length})`} />
          <TabButton active={tab === 'reviews'} onClick={() => setTab('reviews')} icon={<MessageCircle />} label={`Ulasan (${reviews.length})`} />
          <TabButton active={tab === 'analytics'} onClick={() => setTab('analytics')} icon={<Check />} label="Analitik" />
        </div>

        {loading ? <DashboardSkeleton /> : tab === 'bookings' ? (
          <section className="mt-5 space-y-4">
            {upcomingReminders.length > 0 && (
              <div className="overflow-hidden rounded-2xl border border-amber-300 bg-amber-50/90 p-4.5 text-amber-900 shadow-sm">
                <div className="flex items-start gap-3.5">
                  <div className="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl bg-amber-500 text-white font-bold shadow-xs text-base">
                    ⏰
                  </div>
                  <div className="flex-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <h4 className="font-bold text-sm text-amber-950">
                        Pengingat H-1 / Sesi Foto Besok ({upcomingReminders.length} Sesi Terjadwal)
                      </h4>
                      <span className="inline-flex items-center rounded-full bg-amber-200 px-2 py-0.5 text-[10px] font-bold text-amber-900">
                        Penting: Hubungi FG!
                      </span>
                    </div>
                    <p className="mt-0.5 text-xs text-amber-800">
                      Admin, jangan lupa untuk segera mengonfirmasi dan menghubungi Fotografer (FG) untuk jadwal sesi klien berikut:
                    </p>
                    <div className="mt-3 grid gap-2.5 sm:grid-cols-2">
                      {upcomingReminders.map(b => (
                        <div key={b.id} className="flex items-center justify-between gap-2.5 rounded-xl bg-white p-3 border border-amber-200/90 shadow-2xs">
                          <div className="min-w-0 flex-1">
                            <div className="font-bold text-xs text-gray-900 truncate">{b.full_name} ({b.code})</div>
                            <div className="text-[11px] text-amber-800 truncate mt-0.5">
                              📅 <strong>{b.session_date}</strong> • ⏰ {b.session_hour} WITA
                            </div>
                            <div className="text-[11px] text-gray-500 truncate">
                              📍 {b.session_location}
                            </div>
                          </div>
                          <div className="flex items-center gap-1.5 shrink-0">
                            <button
                              type="button"
                              onClick={() => setRescheduleTarget(b)}
                              className="rounded-lg border border-amber-300 bg-amber-100/90 px-2.5 py-1.5 text-[11px] font-bold text-amber-900 transition hover:bg-amber-200 shadow-2xs flex items-center gap-1"
                              title="Ubah jadwal sesi foto"
                            >
                              <CalendarDays className="h-3 w-3" />
                              Ubah
                            </button>
                            <a
                              href={`https://wa.me/${b.whatsapp.replace(/\D/g, '')}`}
                              target="_blank"
                              rel="noreferrer"
                              className="rounded-lg bg-emerald-600 px-3.5 py-1.5 text-[11px] font-bold text-white transition hover:bg-emerald-700 shadow-2xs flex items-center gap-1"
                            >
                              Chat WA
                            </a>
                          </div>
                        </div>
                      ))}
                    </div>
                  </div>
                </div>
              </div>
            )}

            <div className="flex flex-col gap-3 rounded-2xl border border-[var(--line)] bg-white p-3 sm:flex-row sm:items-center sm:justify-between">
              <div className="relative flex-1 sm:max-w-md"><Search className="absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-[var(--muted)]" /><input value={search} onChange={event => setSearch(event.target.value)} className="w-full rounded-xl bg-[var(--surface2)] py-2.5 pl-10 pr-4 text-sm outline-none focus:ring-1 focus:ring-[var(--gold)]" placeholder="Cari nama, kode, WhatsApp..." /></div>
              <div className="flex gap-2 overflow-x-auto pb-1 sm:pb-0"><FilterButton active={filter === 'all'} onClick={() => { setBookingPage(1); setFilter('all'); }}>Semua</FilterButton><FilterButton active={filter === 'needs_action'} onClick={() => { setBookingPage(1); setFilter('needs_action'); }}>Perlu diperiksa</FilterButton><FilterButton active={filter === 'confirmed'} onClick={() => { setBookingPage(1); setFilter('confirmed'); }}>Terverifikasi</FilterButton><FilterButton active={filter === 'completed'} onClick={() => { setBookingPage(1); setFilter('completed'); }}>Selesai</FilterButton><button onClick={() => loadBookings(true)} disabled={refreshing} className="rounded-full border border-[var(--line)] px-3 py-2 text-xs font-bold disabled:opacity-50">{refreshing ? <Loader2 className="h-4 w-4 animate-spin" /> : 'Muat ulang'}</button></div>
            </div>
            <BookingTable
              bookings={bookings} meta={bookingMeta} processing={processing} sort={bookingSort} sortDirection={bookingSortDirection}
              onSort={column => { if (bookingSort === column) setBookingSortDirection(value => value === 'asc' ? 'desc' : 'asc'); else { setBookingSort(column); setBookingSortDirection('asc'); } setBookingPage(1); }}
              onVerify={verify} onViewProof={viewProof} onDelete={deleteBooking} onComplete={markComplete} onSendGallery={sendGallery}
              onReschedule={item => setRescheduleTarget(item)}
              onCreateGallery={item => { setForm({ ...emptyGalleryForm, booking_id: String(item.id), title: formatGalleryTitle(item), client_name: item.full_name }); setShowCreate(true); }}
              onPageChange={setBookingPage} perPage={bookingPerPage} onPerPageChange={value => { setBookingPage(1); setBookingPerPage(value); }}
            />
          </section>
        ) : tab === 'galleries' ? (
          <section className="mt-5 grid gap-4 sm:grid-cols-2 lg:grid-cols-3">{galleries.filter(isGalleryVisible).map(gallery => <GalleryCard key={gallery.id} gallery={gallery} copied={copied === gallery.slug} onCopy={() => copyLink(gallery.slug)} onDelete={() => deleteGallery(gallery.id)} onReopen={() => reopenGallery(gallery.slug)} />)}{!galleries.filter(isGalleryVisible).length && <div className="sm:col-span-2 lg:col-span-3"><Empty icon={<ImageIcon />} title="Belum ada galeri" text="Buat galeri dari booking yang sudah dikonfirmasi." /></div>}</section>
        ) : tab === 'packages' ? (
          <section className="mt-5 grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
            {packages.map((pkg, i) => (
              <PackageCard 
                key={pkg.id} 
                pkg={pkg} 
                onEdit={() => { setPkgForm(pkg); setShowCreatePackage(true); }} 
                onDelete={() => deletePackage(pkg.id)}
                canMoveLeft={i > 0}
                canMoveRight={i < packages.length - 1}
                onMoveLeft={() => movePackage(i, 'left')}
                onMoveRight={() => movePackage(i, 'right')}
              />
            ))}
            {!packages.length && <div className="sm:col-span-2 lg:col-span-3"><Empty icon={<PackageIcon />} title="Belum ada paket" text="Buat paket baru untuk ditampilkan di halaman pemesanan." /></div>}
          </section>
        ) : tab === 'promos' ? (
          <section className="mt-5 grid gap-6 lg:grid-cols-[1fr_1.15fr]">
            <form onSubmit={savePromoSettings} className="rounded-2xl border border-[var(--line)] bg-white p-6 space-y-5 h-fit">
              <div>
                <p className="text-xs font-bold uppercase tracking-[.16em] text-[var(--gold-dark)]">Pengaturan Umum Promo</p>
                <h2 className="mt-1 font-serif text-3xl font-medium">Early Bird, Referral & Sosial Media</h2>
                <p className="mt-1 text-xs text-[var(--muted)]">Nyalakan/matikan promo, atur batas klaim, dan sesuaikan akun resmi IG & TikTok yang wajib di-follow klien.</p>
              </div>

              <div className="rounded-xl border border-[var(--line)] bg-[var(--surface2)]/50 p-4 space-y-3">
                <div className="flex items-center justify-between gap-3">
                  <div>
                    <p className="text-sm font-bold">Promo Early Bird</p>
                    <p className="text-xs text-[var(--muted)]">Otomatis memberi potongan harga jika tanggal sesi dipilih jauh hari.</p>
                  </div>
                  <ToggleSwitch
                    checked={promoForm.early_bird_enabled}
                    onChange={val => setPromoForm(prev => ({
                      ...prev,
                      early_bird_enabled: val,
                      early_bird_min_days: val && prev.early_bird_min_days <= 0 ? 14 : prev.early_bird_min_days,
                    }))}
                  />
                </div>
                <Field label="Minimal Hari Sebelum Sesi (H-berapa)">
                  <NumberInput
                    value={promoForm.early_bird_min_days}
                    onChange={val => setPromoForm(prev => ({
                      ...prev,
                      early_bird_min_days: val,
                      early_bird_enabled: val > 0 ? prev.early_bird_enabled : false,
                    }))}
                    placeholder="Kosongkan untuk mematikan promo (cth: 14)"
                  />
                </Field>
              </div>

              <div className="rounded-xl border border-[var(--line)] bg-[var(--surface2)]/50 p-4 space-y-3">
                <div className="flex items-center justify-between gap-3">
                  <div>
                    <p className="text-sm font-bold">Promo Referral Teman</p>
                    <p className="text-xs text-[var(--muted)]">Klien terverifikasi bisa membagikan kode booking-nya ke teman.</p>
                  </div>
                  <ToggleSwitch
                    checked={promoForm.referral_enabled}
                    onChange={val => setPromoForm(prev => ({
                      ...prev,
                      referral_enabled: val,
                      max_referrals_per_booking: val && prev.max_referrals_per_booking <= 0 ? 3 : prev.max_referrals_per_booking,
                    }))}
                  />
                </div>
                <Field label="Maksimal Teman per 1 Kode Booking">
                  <NumberInput
                    value={promoForm.max_referrals_per_booking}
                    onChange={val => setPromoForm(prev => ({
                      ...prev,
                      max_referrals_per_booking: val,
                      referral_enabled: val > 0 ? prev.referral_enabled : false,
                    }))}
                    placeholder="Kosongkan untuk mematikan promo (cth: 3)"
                  />
                </Field>
              </div>

              <div className="rounded-xl border border-[var(--line)] bg-[var(--surface2)]/50 p-4 space-y-3">
                <div className="flex items-center justify-between gap-3">
                  <div>
                    <p className="text-sm font-bold">Wajib Follow Instagram / TikTok</p>
                    <p className="text-xs text-[var(--muted)]">Semua klien yang booking wajib mengisi username IG/TikTok & centang sudah follow.</p>
                  </div>
                  <ToggleSwitch
                    checked={promoForm.require_social_follow}
                    onChange={val => setPromoForm({ ...promoForm, require_social_follow: val })}
                  />
                </div>
                <div className="grid gap-3 sm:grid-cols-2">
                  <Field label="Username Instagram Resmi">
                    <input
                      value={promoForm.instagram_username}
                      onChange={e => setPromoForm({ ...promoForm, instagram_username: e.target.value })}
                      className="admin-field"
                      placeholder="kleiora.grads"
                    />
                  </Field>
                  <Field label="Username TikTok Resmi">
                    <input
                      value={promoForm.tiktok_username}
                      onChange={e => setPromoForm({ ...promoForm, tiktok_username: e.target.value })}
                      className="admin-field"
                      placeholder="kleiora.grads"
                    />
                  </Field>
                </div>
              </div>

              <button disabled={savingPromo} className="btn-primary w-full py-3.5 text-sm disabled:opacity-50">
                {savingPromo ? <Loader2 className="h-4 w-4 animate-spin" /> : <Check className="h-4 w-4" />}
                {savingPromo ? 'Menyimpan...' : 'Simpan Pengaturan Promo'}
              </button>
            </form>

            <div className="rounded-2xl border border-[var(--line)] bg-white p-6 h-fit">
              <div className="flex items-start justify-between gap-4">
                <div>
                  <p className="text-xs font-bold uppercase tracking-[.16em] text-[var(--gold-dark)]">Skema Diskon & Bonus per Paket</p>
                  <h2 className="mt-1 font-serif text-3xl font-medium">Ringkasan Angka Promo Paket</h2>
                  <p className="mt-1 text-xs text-[var(--muted)]">
                    Gunakan saklar <strong>ON / OFF</strong> di tiap paket untuk mengaktifkan atau mematikan promo per paket dengan 1 klik, atau klik <strong>Atur Angka</strong> untuk mengubah nominalnya.
                  </p>
                </div>
              </div>

              <div className="mt-5 divide-y divide-[var(--line)]">
                {packages.map(pkg => {
                  const isPromoOn = Boolean(pkg.promo_enabled);
                  return (
                    <div key={pkg.id} className={`py-3.5 flex flex-col sm:flex-row sm:items-center justify-between gap-3 transition-opacity ${isPromoOn ? '' : 'opacity-70'}`}>
                      <div>
                        <div className="flex flex-wrap items-center gap-2">
                          <span className="font-bold text-sm">{pkg.name}</span>
                          <span className="text-xs font-semibold text-[var(--gold-dark)]">{formatRupiah(pkg.price)}</span>
                          <span className={`rounded-full px-2 py-0.5 text-[10px] font-bold uppercase ${isPromoOn ? 'bg-emerald-100 text-emerald-800' : 'bg-slate-100 text-slate-600'}`}>
                            {isPromoOn ? 'Promo ON' : 'Promo OFF'}
                          </span>
                        </div>
                        <div className="mt-1.5 flex flex-wrap gap-1.5 text-[11px]">
                          {!isPromoOn ? (
                            <span className="rounded-full bg-gray-100 px-2.5 py-0.5 font-medium text-gray-500">
                              Tidak ikut promo{((pkg.promo_discount || 0) > 0 || (pkg.referral_extra_photos || 0) > 0) ? ` (Tersimpan: ${(pkg.promo_discount || 0) > 0 ? `Diskon ${formatRupiah(pkg.promo_discount)}` : `+${pkg.referral_extra_photos} Foto`})` : ''}
                            </span>
                          ) : (pkg.promo_discount || 0) > 0 ? (
                            <>
                              <span className="rounded-full bg-emerald-50 border border-emerald-200 px-2.5 py-0.5 font-semibold text-emerald-700">
                                Diskon Pembeli: {formatRupiah(pkg.promo_discount)}
                              </span>
                              <span className="rounded-full bg-blue-50 border border-blue-200 px-2.5 py-0.5 font-semibold text-blue-700">
                                Cashback Pengajak: {formatRupiah(pkg.referral_cashback || 0)}
                              </span>
                            </>
                          ) : (
                            <span className="rounded-full bg-gray-100 px-2.5 py-0.5 font-medium text-gray-600">
                              Tanpa Diskon Rupiah
                            </span>
                          )}
                          {isPromoOn && (pkg.referral_extra_photos || 0) > 0 && (
                            <span className="rounded-full bg-amber-50 border border-amber-200 px-2.5 py-0.5 font-semibold text-amber-800">
                              Referral Bonus: +{pkg.referral_extra_photos} Foto Edit (Pengajak & Teman)
                            </span>
                          )}
                        </div>
                      </div>
                      <div className="flex items-center gap-2.5 shrink-0">
                        <ToggleSwitch
                          checked={isPromoOn}
                          disabled={processing === `promo-${pkg.id}`}
                          onChange={() => togglePackagePromo(pkg)}
                        />
                        <button
                          type="button"
                          onClick={() => { setPkgForm(pkg); setShowCreatePackage(true); }}
                          className="btn-secondary shrink-0 px-3.5 py-2 text-xs"
                        >
                          <Edit2 className="h-3.5 w-3.5" /> Atur Angka
                        </button>
                      </div>
                    </div>
                  );
                })}
              </div>
            </div>
          </section>
        ) : tab === 'portfolios' ? (
          <section className="mt-5 grid gap-4 sm:grid-cols-3 lg:grid-cols-4">
            {portfolios.map(p => (
              <PortfolioCard key={p.id} portfolio={p} onEdit={() => { setPortfolioForm(p); setShowCreatePortfolio(true); }} onDelete={() => deletePortfolio(p.id)} />
            ))}
            {!portfolios.length && <div className="sm:col-span-3 lg:grid-cols-4"><Empty icon={<Images />} title="Belum ada portofolio" text="Tambahkan portofolio untuk ditampilkan di halaman utama." /></div>}
          </section>
        ) : tab === 'reviews' ? (
          <section className="mt-5 grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
            {reviews.map(r => (
              <div key={r.id} className="relative overflow-hidden rounded-2xl border border-[var(--line)] bg-white p-5">
                <div className="flex items-start justify-between">
                  <div>
                    <h3 className="font-bold">{r.client_name}</h3>
                    <div className="mt-1 flex text-[var(--gold)]">
                      {Array.from({ length: 5 }).map((_, i) => (
                        <svg key={i} className={`h-4 w-4 ${i < r.rating ? 'fill-current' : 'text-gray-300'}`} viewBox="0 0 20 20"><path d="M9.049 2.927c.3-.921 1.603-.921 1.902 0l1.07 3.292a1 1 0 00.95.69h3.462c.969 0 1.371 1.24.588 1.81l-2.8 2.034a1 1 0 00-.364 1.118l1.07 3.292c.3.921-.755 1.688-1.54 1.118l-2.8-2.034a1 1 0 00-1.175 0l-2.8 2.034c-.784.57-1.838-.197-1.539-1.118l1.07-3.292a1 1 0 00-.364-1.118L2.98 8.72c-.783-.57-.38-1.81.588-1.81h3.461a1 1 0 00.951-.69l1.07-3.292z" /></svg>
                      ))}
                    </div>
                  </div>
                  <div className="flex gap-2">
                    <button onClick={() => toggleReviewApproval(r.id)} className={`flex h-8 items-center rounded-full px-3 text-xs font-bold transition ${r.is_approved ? 'bg-emerald-50 text-emerald-700 hover:bg-emerald-100' : 'bg-gray-100 text-gray-600 hover:bg-gray-200'}`}>
                      {r.is_approved ? 'Sembunyikan' : 'Setujui'}
                    </button>
                    <button onClick={() => deleteReview(r.id)} className="flex h-8 w-8 items-center justify-center rounded-full bg-red-50 text-red-600 transition hover:bg-red-100"><Trash className="h-4 w-4" /></button>
                  </div>
                </div>
                <p className="mt-4 text-sm leading-relaxed text-gray-600">&quot;{r.comment}&quot;</p>
                <p className="mt-4 text-[10px] text-gray-400">{new Date(r.created_at).toLocaleDateString('id-ID', { day: 'numeric', month: 'long', year: 'numeric' })}</p>
              </div>
            ))}
            {!reviews.length && <div className="sm:col-span-2 lg:col-span-3"><Empty icon={<MessageCircle />} title="Belum ada ulasan" text="Ulasan dari klien akan muncul di sini." /></div>}
          </section>
        ) : tab === 'analytics' ? (
          <section className="mt-5 space-y-6">
            <div className="grid grid-cols-2 gap-4 sm:grid-cols-4">
              <Stat icon={<UserRound />} label="Total Pengunjung" value={analytics?.unique_visits || 0} />
              <Stat icon={<Check />} label="Total Tayangan" value={analytics?.total_views || 0} />
              <Stat icon={<ReceiptText />} label="Klien (Booking)" value={stats.total} />
              <Stat icon={<CheckCircle2 />} label="Konversi (%)" value={analytics?.unique_visits ? Math.round((stats.total / (analytics.unique_visits || 1)) * 100) : 0} />
            </div>

            {/* Daily Access Date Traffic Graph */}
            <DailyTrafficChart data={analytics?.daily_traffic} />

            <div className="rounded-2xl border border-[var(--line)] bg-white p-5">
              <h3 className="mb-4 font-bold">Halaman Terpopuler</h3>
              <div className="space-y-3">
                {[{path: '/', label: 'Home'}, {path: '/booking', label: 'Pricelist & Booking'}].map(({path, label}) => {
                    const entry = analytics?.views_by_path?.find(p => p.path === path);
                    return (
                      <div key={path} className="flex items-center justify-between border-b pb-2 text-sm last:border-b-0">
                        <span className="text-gray-600">{label}</span>
                        <span className="font-semibold">{entry?.count ?? 0}</span>
                      </div>
                    );
                  })}
              </div>
            </div>
          </section>
        ) : null}
      </main>

      {showCreate && <CreateGalleryModal form={form} setForm={setForm} bookings={bookings} creating={creating} onClose={() => !creating && setShowCreate(false)} onSubmit={createGallery} />}
      {showCreatePackage && <CreatePackageModal form={pkgForm} setForm={setPkgForm} creating={creating} onClose={() => !creating && setShowCreatePackage(false)} onSubmit={savePackage} />}
      {showCreatePortfolio && <CreatePortfolioModal form={portfolioForm} setForm={setPortfolioForm} creating={creating} onClose={() => !creating && setShowCreatePortfolio(false)} onSubmit={savePortfolio} />}
      {paymentProofPreview && <PaymentProofModal code={paymentProofPreview.code} url={paymentProofPreview.url} processing={processing} onClose={() => setPaymentProofPreview(null)} onVerify={() => { const code = paymentProofPreview.code; setPaymentProofPreview(null); verify(code); }} />}
      {rescheduleTarget && <RescheduleModal booking={rescheduleTarget} onClose={() => setRescheduleTarget(null)} onSubmit={handleReschedule} isSubmitting={processing.startsWith('reschedule-')} />}
      <ConfirmDialog open={!!confirmation} title={confirmation?.title || ''} description={confirmation?.description || ''} confirmLabel={confirmation?.confirmLabel} onCancel={() => resolveConfirmation(false)} onConfirm={() => resolveConfirmation(true)} />
      <style jsx global>{`.admin-field{width:100%;border:1px solid var(--line);border-radius:.75rem;background:var(--bg);padding:.8rem .9rem;font-size:.875rem;outline:none}.admin-field:focus{border-color:var(--gold);box-shadow:0 0 0 3px var(--gold-glow)}`}</style>
    </div>
  );
}

function PaymentProofModal({ code, url, processing, onClose, onVerify }: { code: string; url: string; processing: string; onClose: () => void; onVerify: () => void }) {
  useEffect(() => {
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') onClose();
    };
    // Scroll lock sudah ditangani oleh useBodyScrollLock di parent (DashboardPage).
    // Jangan lock/unlock overflow di sini agar tidak terjadi konflik yang menyebabkan halaman freeze.
    window.addEventListener('keydown', handleKeyDown);
    return () => {
      window.removeEventListener('keydown', handleKeyDown);
    };
  }, [onClose]);

  return <div className="fixed inset-0 z-[90] flex items-end justify-center overflow-hidden overscroll-none bg-black/65 p-0 backdrop-blur-sm sm:items-center sm:p-5" onMouseDown={event => event.target === event.currentTarget && onClose()}>
    <div role="dialog" aria-modal="true" aria-labelledby="payment-proof-title" className="flex max-h-[94vh] w-full flex-col overflow-hidden rounded-t-[2rem] bg-white shadow-2xl sm:max-w-3xl sm:rounded-[2rem]">
      <div className="flex items-start justify-between gap-4 border-b border-[var(--line)] px-6 py-5 sm:px-7"><div><p className="text-xs font-bold uppercase tracking-[.16em] text-[var(--gold-dark)]">Bukti pembayaran</p><h2 id="payment-proof-title" className="mt-1 font-serif text-2xl font-semibold">{code}</h2></div><button type="button" onClick={onClose} className="flex h-9 w-9 shrink-0 items-center justify-center rounded-full border border-[var(--line)] transition hover:bg-[var(--surface2)]" aria-label="Tutup"><X className="h-4 w-4" /></button></div>
      <div className="flex min-h-0 flex-1 items-center justify-center overflow-auto bg-[var(--surface2)] p-4 sm:p-6"><img src={url} alt={`Bukti pembayaran ${code}`} className="max-h-[65vh] max-w-full rounded-xl object-contain shadow-sm" /></div>
      <div className="flex flex-col-reverse gap-2 border-t border-[var(--line)] px-6 py-4 sm:flex-row sm:justify-end sm:px-7"><button type="button" onClick={onClose} className="btn-secondary px-6 py-3 text-sm">Tutup</button><button type="button" onClick={onVerify} disabled={processing !== ''} className="inline-flex items-center justify-center gap-2 rounded-full bg-emerald-700 px-6 py-3 text-sm font-bold text-white transition hover:bg-emerald-800 disabled:opacity-50">{processing === code ? <Loader2 className="h-4 w-4 animate-spin" /> : <CheckCircle2 className="h-4 w-4" />}Verifikasi pembayaran</button></div>
    </div>
  </div>;
}

function todayInMakassar() {
  const parts = new Intl.DateTimeFormat('en', { timeZone: 'Asia/Makassar', year: 'numeric', month: '2-digit', day: '2-digit' }).formatToParts(new Date());
  const value = Object.fromEntries(parts.map(part => [part.type, part.value]));
  return `${value.year}-${value.month}-${value.day}`;
}

interface RescheduleSlot {
  hour: string;
  remaining: number;
  available: boolean;
}

function RescheduleModal({
  booking,
  onClose,
  onSubmit,
  isSubmitting,
}: {
  booking: BookingItem;
  onClose: () => void;
  onSubmit: (newDate: string, newHour: string, newLocation: string, notifyWa: boolean) => Promise<void>;
  isSubmitting: boolean;
}) {
  const [date, setDate] = useState(booking.session_date);
  const [hour, setHour] = useState(booking.session_hour);
  const [location, setLocation] = useState(booking.session_location);
  const [notifyWa, setNotifyWa] = useState(true);
  const [slots, setSlots] = useState<RescheduleSlot[]>([]);
  const [loadingSlots, setLoadingSlots] = useState(false);
  const [error, setError] = useState('');

  const minDate = useMemo(() => todayInMakassar(), []);

  useEffect(() => {
    if (!date) {
      setSlots([]);
      return;
    }
    setLoadingSlots(true);
    setError('');
    apiRequest<{ slots: RescheduleSlot[] }>(`/availability?date=${date}`)
      .then(res => {
        setSlots(res.slots || []);
      })
      .catch(err => {
        setSlots([]);
        setError(err instanceof Error ? err.message : 'Gagal memuat ketersediaan slot');
      })
      .finally(() => setLoadingSlots(false));
  }, [date]);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    if (!date || !hour) {
      setError('Pilih tanggal dan jam sesi.');
      return;
    }
    try {
      await onSubmit(date, hour, location, notifyWa);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Gagal mengubah jadwal');
    }
  };

  const hasChanges = date !== booking.session_date || hour !== booking.session_hour || location !== booking.session_location;

  return (
    <div
      className="fixed inset-0 z-50 flex items-end justify-center overflow-hidden overscroll-none bg-black/60 p-0 backdrop-blur-sm sm:items-center sm:p-4"
      onMouseDown={e => e.target === e.currentTarget && !isSubmitting && onClose()}
    >
      <form
        onSubmit={handleSubmit}
        className="max-h-[92vh] w-full overflow-y-auto overscroll-contain rounded-t-3xl bg-white p-6 shadow-2xl sm:max-w-xl sm:rounded-3xl sm:p-8"
      >
        <div className="flex items-start justify-between">
          <div>
            <p className="text-xs font-bold uppercase tracking-[.16em] text-[var(--gold-dark)]">Reschedule Jadwal</p>
            <h2 className="mt-1 font-serif text-2xl sm:text-3xl font-medium">Ubah Jadwal Sesi Foto</h2>
          </div>
          <button
            type="button"
            onClick={onClose}
            disabled={isSubmitting}
            className="rounded-full border border-[var(--line)] p-2 hover:bg-[var(--surface2)] transition"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        {/* Current info card */}
        <div className="mt-5 rounded-2xl border border-amber-200 bg-amber-50/70 p-4 text-xs">
          <div className="flex items-center justify-between mb-2">
            <span className="font-bold text-amber-950 text-sm">{booking.full_name}</span>
            <span className="font-mono text-[11px] font-semibold bg-amber-100 text-amber-800 px-2 py-0.5 rounded-full">{booking.code}</span>
          </div>
          <div className="grid grid-cols-2 gap-2 text-amber-900">
            <div>
              <span className="text-[10px] uppercase font-bold text-amber-700 block">Paket:</span>
              <span className="font-semibold">{booking.package?.name}</span>
            </div>
            <div>
              <span className="text-[10px] uppercase font-bold text-amber-700 block">Jadwal Saat Ini:</span>
              <span className="font-semibold">{formatDate(booking.session_date)} · {booking.session_hour}.00 WITA</span>
            </div>
            <div className="col-span-2">
              <span className="text-[10px] uppercase font-bold text-amber-700 block">Lokasi Saat Ini:</span>
              <span className="font-semibold truncate block">{booking.session_location}</span>
            </div>
          </div>
        </div>

        {error && (
          <div className="mt-4 rounded-xl border border-red-200 bg-red-50 p-3.5 text-xs text-red-700 flex items-start gap-2">
            <span>{error}</span>
          </div>
        )}

        <div className="mt-5 space-y-4">
          <Field label="Pilih Tanggal Sesi Baru">
            <input
              type="date"
              required
              min={minDate}
              value={date}
              onChange={e => {
                const newD = e.target.value;
                setDate(newD);
                if (newD !== booking.session_date) {
                  setHour('');
                } else {
                  setHour(booking.session_hour);
                }
              }}
              className="admin-field"
            />
          </Field>

          <Field label="Pilih Jam Sesi Baru (WITA)">
            <select
              required
              disabled={!date || loadingSlots}
              value={hour}
              onChange={e => setHour(e.target.value)}
              className="admin-field"
            >
              <option value="">{loadingSlots ? 'Memeriksa ketersediaan slot...' : 'Pilih jam sesi'}</option>
              {slots.map(s => {
                const isCurrent = date === booking.session_date && s.hour === booking.session_hour;
                const canSelect = s.available || isCurrent;
                return (
                  <option key={s.hour} value={s.hour} disabled={!canSelect}>
                    {s.hour}.00 WITA
                    {isCurrent ? ' (Jadwal saat ini)' : s.available ? ` (${s.remaining} slot tersisa)` : ' — Penuh'}
                  </option>
                );
              })}
            </select>
          </Field>

          <Field label="Lokasi Sesi Foto">
            <input
              type="text"
              required
              value={location}
              onChange={e => setLocation(e.target.value)}
              placeholder="Contoh: Menara Pinisi UNM / Studio Kleiora"
              className="admin-field"
            />
          </Field>

          <div className="rounded-xl border border-[var(--line)] bg-[var(--surface2)]/60 p-3.5">
            <label className="flex items-center gap-2.5 cursor-pointer">
              <input
                type="checkbox"
                checked={notifyWa}
                onChange={e => setNotifyWa(e.target.checked)}
                className="h-4 w-4 rounded border-gray-300 text-[var(--gold)] focus:ring-[var(--gold)]"
              />
              <span className="text-xs font-semibold text-gray-800">
                Kirim pesan konfirmasi perubahan jadwal ke WhatsApp klien setelah disimpan
              </span>
            </label>
          </div>
        </div>

        <div className="mt-7 flex gap-3">
          <button
            type="button"
            onClick={onClose}
            disabled={isSubmitting}
            className="btn-secondary flex-1 px-5 py-3.5 text-sm"
          >
            Batal
          </button>
          <button
            type="submit"
            disabled={isSubmitting || !hasChanges || !hour}
            className="btn-primary flex-[1.5] px-5 py-3.5 text-sm disabled:opacity-50"
          >
            {isSubmitting ? <Loader2 className="h-4 w-4 animate-spin" /> : <Check className="h-4 w-4" />}
            {isSubmitting ? 'Menyimpan Jadwal...' : 'Simpan Jadwal Baru'}
          </button>
        </div>
      </form>
    </div>
  );
}

interface BookingTableProps {
  bookings: BookingItem[]; meta: BookingMeta; processing: string; sort: BookingSort; sortDirection: 'asc' | 'desc'; perPage: number;
  onSort: (column: BookingSort) => void; onVerify: (code: string) => void; onViewProof: (code: string) => void;
  onCreateGallery: (item: BookingItem) => void; onDelete: (code: string) => void; onComplete: (code: string) => void;
  onSendGallery: (item: BookingItem) => void;
  onReschedule: (item: BookingItem) => void;
  onPageChange: (page: number) => void; onPerPageChange: (perPage: number) => void;
}

function BookingTable(props: BookingTableProps) {
  const { bookings, meta, sort, sortDirection, onSort, onPageChange, perPage, onPerPageChange } = props;
  const start = meta.total ? (meta.page - 1) * meta.per_page + 1 : 0;
  const end = Math.min(meta.page * meta.per_page, meta.total);

  if (!bookings.length) return <div className="mt-4"><Empty icon={<Search />} title="Booking tidak ditemukan" text="Coba ubah kata pencarian atau filter status." /></div>;

  return <>
    <div className="mt-4 hidden overflow-x-auto rounded-2xl border border-[var(--line)] bg-white lg:block">
      <table className="w-full min-w-[1050px] text-left text-sm">
        <thead className="border-b border-[var(--line)] bg-[var(--surface2)] text-[11px] uppercase tracking-wider text-[var(--muted)]">
          <tr>
            <SortableHeader label="Klien" column="full_name" active={sort} direction={sortDirection} onSort={onSort} />
            <SortableHeader label="Jadwal" column="session_date" active={sort} direction={sortDirection} onSort={onSort} />
            <th className="px-4 py-3 font-bold">Paket</th>
            <SortableHeader label="Pembayaran" column="amount_due" active={sort} direction={sortDirection} onSort={onSort} />
            <th className="px-4 py-3 font-bold">Status</th>
            <th className="px-4 py-3 text-right font-bold">Aksi</th>
          </tr>
        </thead>
        <tbody className="divide-y divide-[var(--line)]">
          {bookings.map(item => <BookingTableRow key={item.id} item={item} {...props} />)}
        </tbody>
      </table>
    </div>
    <div className="mt-4 space-y-3 lg:hidden">
      {bookings.map(item => <BookingCard key={item.id} item={item} processing={props.processing} onVerify={props.onVerify} onViewProof={props.onViewProof} onDelete={props.onDelete} onComplete={props.onComplete} onSendGallery={props.onSendGallery} onReschedule={() => props.onReschedule(item)} onCreateGallery={() => props.onCreateGallery(item)} />)}
    </div>
    <div className="mt-4 flex flex-col gap-3 rounded-2xl border border-[var(--line)] bg-white px-4 py-3 sm:flex-row sm:items-center sm:justify-between">
      <div className="flex items-center gap-3 text-xs text-[var(--muted)]">
        <span>Menampilkan <strong className="text-[var(--text)]">{start}–{end}</strong> dari <strong className="text-[var(--text)]">{meta.total}</strong></span>
        <label className="flex items-center gap-2">Baris
          <select value={perPage} onChange={event => onPerPageChange(Number(event.target.value))} className="rounded-lg border border-[var(--line)] bg-white px-2 py-1.5 text-xs text-[var(--text)]">
            <option value={10}>10</option><option value={25}>25</option><option value={50}>50</option>
          </select>
        </label>
      </div>
      <div className="flex items-center justify-between gap-3 sm:justify-end">
        <button onClick={() => onPageChange(meta.page - 1)} disabled={meta.page <= 1} className="rounded-full border border-[var(--line)] px-3 py-2 text-xs font-bold disabled:cursor-not-allowed disabled:opacity-40">Sebelumnya</button>
        <span className="whitespace-nowrap text-xs text-[var(--muted)]">Halaman <strong className="text-[var(--text)]">{meta.page}</strong> dari <strong className="text-[var(--text)]">{Math.max(meta.total_pages, 1)}</strong></span>
        <button onClick={() => onPageChange(meta.page + 1)} disabled={meta.page >= meta.total_pages} className="rounded-full border border-[var(--line)] px-3 py-2 text-xs font-bold disabled:cursor-not-allowed disabled:opacity-40">Berikutnya</button>
      </div>
    </div>
  </>;
}

function SortableHeader({ label, column, active, direction, onSort }: { label: string; column: BookingSort; active: BookingSort; direction: 'asc' | 'desc'; onSort: (column: BookingSort) => void }) {
  return <th className="px-4 py-3 font-bold"><button onClick={() => onSort(column)} className="inline-flex items-center gap-1 hover:text-[var(--text)]">{label}<span aria-hidden="true" className={active === column ? 'text-[var(--gold-dark)]' : 'text-transparent'}>{direction === 'asc' ? '▲' : '▼'}</span></button></th>;
}

function BookingTableRow({ item, processing, onVerify, onViewProof, onCreateGallery, onDelete, onComplete, onSendGallery, onReschedule }: BookingTableProps & { item: BookingItem }) {
  const whatsapp = item.whatsapp.replace(/[^0-9]/g, '').replace(/^0/, '62');
  const isCompleted = item.status === 'completed';
  const hasGallery = !!item.gallery;
  const hasUnsentGallery = hasGallery && !item.gallery?.gallery_sent_at;
  const canReschedule = !['completed', 'cancelled', 'expired'].includes(item.status);
  const sendReceipt = () => {
    const dateStr = new Date(`${item.session_date}T00:00:00`).toLocaleDateString('id-ID', { day: 'numeric', month: 'long', year: 'numeric' });
    const bonusLine = (item.bonus_edited_photos || 0) > 0 ? `\n● Bonus Kuota Edit: +${item.bonus_edited_photos} foto` : '';
    const cashbackLine = (item.earned_referral_cashback || 0) > 0 ? `\n● Cashback Referral Terkumpul: ${formatRupiah(item.earned_referral_cashback)} (dipotong saat pelunasan)` : '';
    const referralInvite = `\n\n🎁 *Ajak Teman Wisuda:* Bagikan kode referral *${item.code}* ke teman satu kampusmu saat mereka booking di Kleiora.grads untuk dapat cashback / bonus extra foto edit!`;
    const message = `Halo kak *${item.full_name}*, terima kasih ya!\n\nPembayaran untuk sesi foto wisuda dengan Kleiora.grads (*Kode: ${item.code}*) sudah kami terima dan verifikasi.\n\n*Detail Sesi:*\n● Tanggal: ${dateStr}\n● Waktu: ${item.session_hour}.00 WITA\n● Lokasi: ${item.session_location}\n● Paket: ${item.package.name}${bonusLine}${cashbackLine}${referralInvite}\n\nKami tunggu kehadirannya ya kak!`;
    window.open(`https://wa.me/${whatsapp}?text=${encodeURIComponent(message)}`, '_blank');
  };
  const smallButton = 'inline-flex items-center justify-center gap-1 rounded-full border border-[var(--line)] px-2.5 py-1.5 text-[11px] font-bold disabled:opacity-40';
  const socialHandleClean = (item.social_username || '').replace(/^@+/, '');
  const socialUrl = socialHandleClean
    ? item.social_platform === 'tiktok'
      ? `https://www.tiktok.com/@${encodeURIComponent(socialHandleClean)}`
      : `https://instagram.com/${encodeURIComponent(socialHandleClean)}`
    : '';

  return <tr className="align-top hover:bg-[var(--surface2)]/50">
    <td className="px-4 py-4">
      <div className="font-bold">{item.full_name}</div>
      <div className="mt-1 text-xs text-[var(--muted)]">{item.campus_name}</div>
      <div className="mt-1 font-mono text-[11px] text-[var(--muted)]">{item.code}</div>
      <div className="mt-2 flex flex-wrap items-center gap-2">
        <a href={`https://wa.me/${whatsapp}`} target="_blank" rel="noreferrer" className="inline-flex items-center gap-1 text-xs font-bold text-emerald-700"><MessageCircle className="h-3 w-3" />{item.whatsapp}</a>
        {socialHandleClean && (
          <a href={socialUrl} target="_blank" rel="noreferrer" className="inline-flex items-center gap-1 rounded-full bg-[var(--surface2)] px-2 py-0.5 text-[11px] font-semibold text-[var(--gold-dark)] hover:underline" title="Klik untuk cek profil & status follow klien">
            {item.social_platform === 'tiktok' ? 'TikTok' : 'IG'}: @{socialHandleClean} <ExternalLink className="h-2.5 w-2.5" />
          </a>
        )}
      </div>
    </td>
    <td className="px-4 py-4">
      <div className="flex items-center gap-1.5">
        <span className="font-semibold">{formatDate(item.session_date)} · {item.session_hour}.00</span>
        {canReschedule && (
          <button
            type="button"
            onClick={() => onReschedule(item)}
            disabled={processing !== ''}
            className="rounded-full p-1 text-[var(--gold-dark)] hover:bg-[var(--surface2)] hover:text-amber-800 transition"
            title="Ubah Jadwal Sesi"
          >
            <Edit2 className="h-3 w-3" />
          </button>
        )}
      </div>
      <div className="mt-2 flex items-center gap-1 text-xs text-[var(--muted)]"><MapPin className="h-3 w-3" />{item.session_location}</div>
    </td>
    <td className="px-4 py-4">
      <div className="font-semibold">{item.package.name}</div>
      {(item.bonus_edited_photos || 0) > 0 && (
        <span className="mt-1 inline-flex items-center gap-1 rounded-full bg-amber-50 border border-amber-200 px-2 py-0.5 text-[10px] font-bold text-amber-800">
          <Gift className="h-2.5 w-2.5" /> +{item.bonus_edited_photos} foto edit
        </span>
      )}
      {item.referred_by_code && (
        <div className="mt-1 text-[10px] text-[var(--muted)]">Ref: <span className="font-mono font-semibold">{item.referred_by_code}</span></div>
      )}
    </td>
    <td className="px-4 py-4">
      <div className="font-semibold">{formatRupiah(item.amount_due)}</div>
      <div className="mt-1 text-xs text-[var(--muted)]">{item.payment_type === 'dp' ? 'DP 50%' : item.payment_type === 'dp_custom' ? 'DP Custom' : 'Pembayaran penuh'}</div>
      {(item.discount_amount || 0) > 0 && (
        <div className="mt-1 text-[11px] font-semibold text-emerald-700">
          Diskon -{formatRupiah(item.discount_amount)} ({item.promo_type === 'early_bird+referral' ? 'Early Bird + Ref' : item.promo_type === 'referral' ? 'Referral' : 'Early Bird'})
        </div>
      )}
      {(item.earned_referral_cashback || 0) > 0 && (
        <div className="mt-1 inline-flex items-center gap-1 rounded-full bg-emerald-50 border border-emerald-200 px-2 py-0.5 text-[10px] font-bold text-emerald-800">
          Cashback: {formatRupiah(item.earned_referral_cashback)} ({item.referral_count || 1} teman)
        </div>
      )}
    </td>
    <td className="px-4 py-4"><Status value={bookingDisplayStatus(item)} /></td>
    <td className="px-4 py-4"><div className="ml-auto flex flex-nowrap justify-end gap-1.5">
      {item.payment_status === 'submitted' && !item.payment_order_id && !isCompleted && <><button onClick={() => onViewProof(item.code)} disabled={processing !== ''} className={smallButton}><ExternalLink className="h-3 w-3" />Lihat bukti</button><button onClick={() => onVerify(item.code)} disabled={processing !== ''} className={`${smallButton} border-emerald-700 bg-emerald-700 text-white`}><CheckCircle2 className="h-3 w-3" />Verifikasi</button></>}
      {isCompleted ? (hasUnsentGallery && <button onClick={() => onSendGallery(item)} className={`${smallButton} text-blue-700`}><Images className="h-3 w-3" />Kirim galeri</button>) : hasGallery && item.payment_status === 'verified' ? <>{hasUnsentGallery && <button onClick={() => onSendGallery(item)} className={`${smallButton} text-blue-700`}><Images className="h-3 w-3" />Kirim galeri</button>}<button onClick={() => onComplete(item.code)} disabled={processing !== ''} className={`${smallButton} text-emerald-700`}><CheckCircle2 className="h-3 w-3" />Selesai</button></> : item.status === 'confirmed' ? <><button onClick={sendReceipt} className={`${smallButton} text-emerald-700`}><MessageCircle className="h-3 w-3" />Kirim resi</button><button onClick={() => onCreateGallery(item)} className={smallButton}><Plus className="h-3 w-3" />Buat galeri</button></> : null}
      {canReschedule && (
        <button
          type="button"
          onClick={() => onReschedule(item)}
          disabled={processing !== ''}
          className={`${smallButton} border-amber-300 bg-amber-50 text-amber-800 hover:bg-amber-100`}
          title="Ubah jadwal sesi foto (reschedule)"
        >
          <CalendarDays className="h-3 w-3 text-amber-700" />Ubah Jadwal
        </button>
      )}
      {(!item.payment_order_id || item.status === 'expired' || item.payment_status === 'expired') && <button onClick={() => onDelete(item.code)} disabled={processing !== ''} className={`${smallButton} border-red-200 bg-red-50 text-red-700`}><Trash className="h-3 w-3" />Hapus</button>}
    </div></td>
  </tr>;
}

function BookingCard({ item, processing, onVerify, onViewProof, onCreateGallery, onDelete, onComplete, onSendGallery, onReschedule }: { item: BookingItem; processing: string; onVerify: (code: string) => void; onViewProof: (code: string) => void; onCreateGallery: () => void; onDelete: (code: string) => void; onComplete: (code: string) => void; onSendGallery: (item: BookingItem) => void; onReschedule: () => void }) {
  const whatsapp = item.whatsapp.replace(/[^0-9]/g, '').replace(/^0/, '62');
  const hasGallery = !!item.gallery;
  const hasUnsentGallery = hasGallery && !item.gallery?.gallery_sent_at;
  const isCompleted = item.status === 'completed';
  const canReschedule = !['completed', 'cancelled', 'expired'].includes(item.status);

  const handleSendReceipt = () => {
    const dateStr = new Date(`${item.session_date}T00:00:00`).toLocaleDateString('id-ID', { day: 'numeric', month: 'long', year: 'numeric' });
    const bonusLine = (item.bonus_edited_photos || 0) > 0 ? `\n● Bonus Kuota Edit: +${item.bonus_edited_photos} foto` : '';
    const cashbackLine = (item.earned_referral_cashback || 0) > 0 ? `\n● Cashback Referral Terkumpul: ${formatRupiah(item.earned_referral_cashback)} (dipotong saat pelunasan)` : '';
    const referralInvite = `\n\n🎁 *Ajak Teman Wisuda:* Bagikan kode referral *${item.code}* ke teman satu kampusmu saat mereka booking di Kleiora.grads untuk dapat cashback / bonus extra foto edit!`;
    const message = `Halo kak *${item.full_name}*, terima kasih ya!\n\nPembayaran untuk sesi foto wisuda dengan Kleiora.grads (*Kode: ${item.code}*) sudah kami terima dan verifikasi.\n\n*Detail Sesi:*\n● Tanggal: ${dateStr}\n● Waktu: ${item.session_hour}.00 WITA\n● Lokasi: ${item.session_location}\n● Paket: ${item.package.name}${bonusLine}${cashbackLine}${referralInvite}\n\nKami tunggu kehadirannya ya kak! Jika ada pertanyaan lebih lanjut, silakan balas pesan ini.`;
    window.open(`https://wa.me/${whatsapp}?text=${encodeURIComponent(message)}`, '_blank');
  };
  const socialHandleClean = (item.social_username || '').replace(/^@+/, '');
  const socialUrl = socialHandleClean
    ? item.social_platform === 'tiktok'
      ? `https://www.tiktok.com/@${encodeURIComponent(socialHandleClean)}`
      : `https://instagram.com/${encodeURIComponent(socialHandleClean)}`
    : '';

  return <article className="rounded-2xl border border-[var(--line)] bg-white p-5 transition hover:border-[#d4c4ac] hover:shadow-sm"><div className="grid gap-5"><div><div className="flex flex-wrap items-center gap-2"><h2 className="font-bold">{item.full_name}</h2><Status value={bookingDisplayStatus(item)} /></div><p className="mt-1 text-xs text-[var(--muted)]">{item.campus_name} · <span className="font-mono">{item.code}</span></p><div className="mt-3 flex flex-wrap items-center gap-2"><a href={`https://wa.me/${whatsapp}`} target="_blank" rel="noreferrer" className="inline-flex items-center gap-1.5 text-xs font-bold text-emerald-700"><MessageCircle className="h-3.5 w-3.5" />{item.whatsapp}</a>{socialHandleClean && <a href={socialUrl} target="_blank" rel="noreferrer" className="inline-flex items-center gap-1 rounded-full bg-[var(--surface2)] px-2.5 py-0.5 text-[11px] font-semibold text-[var(--gold-dark)] hover:underline">{item.social_platform === 'tiktok' ? 'TikTok' : 'IG'}: @{socialHandleClean} <ExternalLink className="h-3 w-3" /></a>}</div></div><div className="space-y-2 text-sm"><p className="flex items-center gap-2 font-semibold"><CalendarDays className="h-4 w-4 text-[var(--gold-dark)]" />{formatDate(item.session_date)} · {item.session_hour}.00</p><p className="flex items-center gap-2 text-xs text-[var(--muted)]"><MapPin className="h-3.5 w-3.5" />{item.session_location}</p></div><div><p className="text-sm font-semibold">{item.package.name}</p><p className="mt-1 text-xs text-[var(--muted)]">{item.payment_type === 'dp' ? 'DP 50%' : item.payment_type === 'dp_custom' ? 'DP Custom' : 'Pembayaran penuh'} · {formatRupiah(item.amount_due)}</p><div className="mt-1.5 flex flex-wrap gap-1.5">{(item.discount_amount || 0) > 0 && <span className="rounded-full bg-emerald-50 border border-emerald-200 px-2 py-0.5 text-[10px] font-bold text-emerald-700">Diskon -{formatRupiah(item.discount_amount)}</span>}{(item.bonus_edited_photos || 0) > 0 && <span className="rounded-full bg-amber-50 border border-amber-200 px-2 py-0.5 text-[10px] font-bold text-amber-800">+{item.bonus_edited_photos} foto edit</span>}{(item.earned_referral_cashback || 0) > 0 && <span className="rounded-full bg-emerald-50 border border-emerald-200 px-2 py-0.5 text-[10px] font-bold text-emerald-800">Cashback Referral: {formatRupiah(item.earned_referral_cashback)} ({item.referral_count || 1} teman)</span>}{item.referred_by_code && <span className="rounded-full bg-gray-100 px-2 py-0.5 text-[10px] font-mono text-gray-700">Ref: {item.referred_by_code}</span>}</div></div><div className="flex flex-nowrap gap-2 overflow-x-auto pb-2">
              {item.payment_status === 'submitted' && !item.payment_order_id && !isCompleted && <><button onClick={() => onViewProof(item.code)} disabled={processing !== ''} className="btn-secondary flex-shrink-0 whitespace-nowrap px-3 py-2 text-xs">{processing === `proof-${item.code}` ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <ExternalLink className="h-3.5 w-3.5" />}Lihat bukti</button><button onClick={() => onVerify(item.code)} disabled={processing !== ''} className="flex flex-shrink-0 whitespace-nowrap items-center justify-center gap-2 rounded-full bg-emerald-700 px-3 py-2 text-xs font-bold text-white disabled:opacity-50">{processing === item.code ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <CheckCircle2 className="h-3.5 w-3.5" />}Verifikasi</button></>}
              {isCompleted ? (
                <>
                  <span className="flex-shrink-0 whitespace-nowrap inline-flex items-center justify-center gap-1.5 rounded-full bg-emerald-50 px-3 py-2 text-xs font-bold text-emerald-700 border border-emerald-200"><CheckCircle2 className="h-3.5 w-3.5" />Selesai</span>
                  {hasUnsentGallery && <button onClick={() => onSendGallery(item)} className="btn-secondary flex-shrink-0 whitespace-nowrap px-3 py-2 text-xs border-blue-200 text-blue-700 hover:bg-blue-50"><Images className="h-3.5 w-3.5" />Kirim Galeri WA</button>}
                </>
              ) : hasGallery && item.payment_status === 'verified' ? (
                <>
                  {hasUnsentGallery && <button onClick={() => onSendGallery(item)} className="btn-secondary flex-shrink-0 whitespace-nowrap px-3 py-2 text-xs border-blue-200 text-blue-700 hover:bg-blue-50"><Images className="h-3.5 w-3.5" />Kirim Galeri WA</button>}
                  <button onClick={() => onComplete(item.code)} disabled={processing !== ''} className="btn-secondary flex-shrink-0 whitespace-nowrap px-3 py-2 text-xs text-emerald-700 border-emerald-200"><CheckCircle2 className="h-3.5 w-3.5" />Tandai selesai</button>
                </>
              ) : item.status === 'confirmed' ? (
                <>
                  <button onClick={handleSendReceipt} className="btn-secondary flex-shrink-0 whitespace-nowrap px-3 py-2 text-xs border-emerald-200 text-emerald-700 hover:bg-emerald-50"><MessageCircle className="h-3.5 w-3.5" />Kirim resi</button>
                  <button onClick={onCreateGallery} className="btn-secondary flex-shrink-0 whitespace-nowrap px-3 py-2 text-xs"><Plus className="h-3.5 w-3.5" />Buat galeri</button>
                </>
              ) : item.payment_status === 'pending' ? (
                <span className="text-xs text-[var(--muted)]">Menunggu pembayaran</span>
              ) : null}
              {canReschedule && (
                <button
                  type="button"
                  onClick={onReschedule}
                  disabled={processing !== ''}
                  className="btn-secondary flex-shrink-0 whitespace-nowrap px-3 py-2 text-xs border-amber-300 text-amber-800 bg-amber-50 hover:bg-amber-100"
                >
                  <CalendarDays className="h-3.5 w-3.5 text-amber-700" />Ubah Jadwal
                </button>
              )}
              {(!item.payment_order_id || item.status === 'expired' || item.payment_status === 'expired') && <button onClick={() => onDelete(item.code)} disabled={processing !== ''} className="flex-shrink-0 whitespace-nowrap flex items-center justify-center gap-2 rounded-full border border-red-200 bg-red-50 px-3 py-2 text-xs font-bold text-red-700 hover:bg-red-100 disabled:opacity-50"><Trash className="h-3.5 w-3.5" />Hapus</button>}
            </div></div></article>;
}

function GalleryCard({ gallery, copied, onCopy, onDelete, onReopen }: { gallery: GalleryItem; copied: boolean; onCopy: () => void; onDelete: () => void; onReopen?: () => void }) {
  const count = gallery.photos?.length || 0;
  const selected = gallery.selection?.total_selected || 0;
  const photo = gallery.photos?.[0];
  const isSubmitted = gallery.status === 'submitted';
  return (<article className="relative overflow-hidden rounded-2xl border border-[var(--line)] bg-white">
    <button onClick={onDelete} className="absolute right-3 top-3 z-10 flex h-8 w-8 items-center justify-center rounded-full bg-white/80 text-red-600 shadow-sm backdrop-blur transition hover:bg-red-50 hover:text-red-700" aria-label="Hapus galeri"><Trash className="h-4 w-4" /></button>
    <div className="flex h-28 items-center justify-center overflow-hidden bg-[var(--surface2)]">{photo ? <img src={`https://lh3.googleusercontent.com/d/${encodeURIComponent(photo.drive_file_id)}=w600`} alt="Thumbnail" className="h-full w-full object-cover" /> : <Images className="h-8 w-8 text-[var(--gold-dark)]" />}</div>
    <div className="p-5">
      <div className="flex items-start justify-between gap-3"><div><Status value={isSubmitted ? 'selection_submitted' : gallery.status} /><h2 className="mt-3 font-serif text-2xl font-semibold leading-tight">{gallery.title}</h2><p className="mt-1 text-xs text-[var(--muted)]">{gallery.client_name || 'Tanpa nama klien'}</p></div><span className="shrink-0 rounded-full bg-[var(--surface2)] px-3 py-1 text-xs font-bold">{count} foto</span></div>
      <div className="mt-5"><div className="mb-2 flex justify-between text-xs"><span className="text-[var(--muted)]">Pilihan klien</span><strong>{selected} / {gallery.max_selection || '∞'}</strong></div><div className="h-1.5 overflow-hidden rounded-full bg-[var(--surface2)]"><div className="h-full rounded-full bg-[var(--gold)]" style={{ width: `${gallery.max_selection ? Math.min(100, selected / gallery.max_selection * 100) : 0}%` }} /></div></div>
      <div className="mt-5 flex gap-2">
        <Link href={`/g/${gallery.slug}`} target="_blank" className="btn-secondary flex-1 px-3 py-2.5 text-xs"><ExternalLink className="h-3.5 w-3.5" />Lihat</Link>
        {isSubmitted && onReopen ? (
          <button onClick={onReopen} className="btn-secondary flex-1 px-3 py-2.5 text-xs border-amber-300 text-amber-800 bg-amber-50 hover:bg-amber-100" title="Buka kembali akses galeri untuk klien"><RotateCcw className="h-3.5 w-3.5" />Buka Akses</button>
        ) : (
          <button onClick={onCopy} className="btn-primary flex-1 px-3 py-2.5 text-xs">{copied ? <Check className="h-3.5 w-3.5" /> : <Copy className="h-3.5 w-3.5" />}{copied ? 'Tersalin' : 'Salin link'}</button>
        )}
      </div>
    </div>
  </article>);
}

function CreateGalleryModal({ form, setForm, bookings, creating, onClose, onSubmit }: { form: typeof emptyGalleryForm; setForm: React.Dispatch<React.SetStateAction<typeof emptyGalleryForm>>; bookings: BookingItem[]; creating: boolean; onClose: () => void; onSubmit: (event: FormEvent) => void }) {
  return <div className="fixed inset-0 z-50 flex items-end justify-center overflow-hidden overscroll-none bg-black/60 p-0 backdrop-blur-sm sm:items-center sm:p-4" onMouseDown={event => event.target === event.currentTarget && onClose()}><form onSubmit={onSubmit} className="max-h-[92vh] w-full overflow-y-auto overscroll-contain rounded-t-3xl bg-white p-6 shadow-2xl sm:max-w-xl sm:rounded-3xl sm:p-8"><div className="flex items-start justify-between"><div><p className="text-xs font-bold uppercase tracking-[.16em] text-[var(--gold-dark)]">Galeri klien</p><h2 className="mt-1 font-serif text-3xl">Buat galeri pilihan</h2><p className="mt-2 text-xs leading-5 text-[var(--muted)]">Folder Drive harus dapat dilihat oleh siapa saja yang memiliki link.</p></div><button type="button" onClick={onClose} disabled={creating} className="rounded-full border border-[var(--line)] p-2"><X className="h-4 w-4" /></button></div><div className="mt-7 space-y-4"><Field label="Hubungkan ke booking"><select value={form.booking_id} onChange={event => { const booking = bookings.find(item => item.id === Number(event.target.value)); setForm({ ...form, booking_id: event.target.value, title: booking ? formatGalleryTitle(booking) : form.title, client_name: booking?.full_name || form.client_name, max_selection: 0 }); }} className="admin-field"><option value="">Tanpa booking</option>{bookings.filter(item => item.status === 'confirmed').map(item => <option key={item.id} value={item.id}>{item.full_name} · {item.package.name}</option>)}</select></Field><div className="grid gap-4 sm:grid-cols-2"><Field label="Judul galeri"><input required value={form.title} onChange={event => setForm({ ...form, title: event.target.value })} className="admin-field" placeholder="Wisuda UNM" /></Field><Field label="Nama klien"><input value={form.client_name} onChange={event => setForm({ ...form, client_name: event.target.value })} className="admin-field" /></Field></div><Field label="Link folder Google Drive publik"><input required type="url" value={form.drive_url} onChange={event => setForm({ ...form, drive_url: event.target.value })} className="admin-field" placeholder="https://drive.google.com/drive/folders/..." /></Field><Field label="Kuota pilihan"><NumberInput value={form.max_selection} onChange={val => setForm({ ...form, max_selection: val })} placeholder="0" /><span className="mt-1 block text-[11px] text-[var(--muted)]">Isi 0 agar mengikuti kuota paket atau tanpa batas.</span></Field></div><div className="mt-7 flex gap-3"><button type="button" onClick={onClose} disabled={creating} className="btn-secondary flex-1 px-5 py-3.5 text-sm">Batal</button><button disabled={creating} className="btn-primary flex-[1.5] px-5 py-3.5 text-sm disabled:opacity-50">{creating ? <Loader2 className="h-4 w-4 animate-spin" /> : <Plus className="h-4 w-4" />}{creating ? 'Memuat foto...' : 'Simpan & Muat Foto'}</button></div></form></div>;
}

function Stat({ icon, label, value, emphasis = false }: { icon: React.ReactNode; label: string; value: number; emphasis?: boolean }) { return <div className={`rounded-2xl border p-4 sm:p-5 ${emphasis ? 'border-amber-300 bg-amber-50' : 'border-[var(--line)] bg-white'}`}><div className="flex items-center justify-between"><span className={`flex h-9 w-9 items-center justify-center rounded-xl [&>svg]:h-4 [&>svg]:w-4 ${emphasis ? 'bg-amber-200 text-amber-900' : 'bg-[var(--surface2)] text-[var(--gold-dark)]'}`}>{icon}</span><strong className="font-serif text-3xl">{value.toLocaleString('id-ID')}</strong></div><p className="mt-3 text-[11px] font-bold uppercase tracking-wider text-[var(--muted)]">{label}</p></div>; }
function TabButton({ active, onClick, icon, label }: { active: boolean; onClick: () => void; icon: React.ReactNode; label: string }) { return <button onClick={onClick} className={`flex flex-1 items-center justify-center gap-2 rounded-xl px-4 py-2.5 text-xs font-bold sm:flex-none ${active ? 'bg-[var(--text)] text-white' : 'text-[var(--muted)] hover:bg-[var(--surface2)]'} [&>svg]:h-4 [&>svg]:w-4`}>{icon}{label}</button>; }
function FilterButton({ active, onClick, children }: { active: boolean; onClick: () => void; children: React.ReactNode }) { return <button onClick={onClick} className={`whitespace-nowrap rounded-full px-3 py-2 text-xs font-bold ${active ? 'bg-[var(--gold-glow)] text-[var(--gold-dark)]' : 'text-[var(--muted)] hover:bg-[var(--surface2)]'}`}>{children}</button>; }
function Field({ label, children }: { label: string; children: React.ReactNode }) { return <label className="block"><span className="mb-2 block text-xs font-bold">{label}</span>{children}</label>; }
function NumberInput({ value, onChange, className = "admin-field", placeholder = "0", required = false }: { value: number | undefined | null; onChange: (val: number) => void; className?: string; placeholder?: string; required?: boolean }) {
  const displayVal = value === 0 || value === undefined || value === null ? '' : value.toLocaleString('id-ID');
  return (
    <input
      type="text"
      inputMode="numeric"
      required={required}
      placeholder={placeholder}
      value={displayVal}
      onChange={e => {
        const cleaned = e.target.value.replace(/\D/g, '');
        onChange(cleaned === '' ? 0 : parseInt(cleaned, 10));
      }}
      className={className}
    />
  );
}
function bookingDisplayStatus(item: BookingItem) {
  if (['payment_review', 'refunded'].includes(item.payment_status)) return item.payment_status;
  if (item.status === 'completed' || item.status === 'expired') return item.status;
  return item.payment_status;
}
function Status({ value }: { value: string }) { const styles: Record<string, string> = { verified: 'bg-emerald-100 text-emerald-800', confirmed: 'bg-emerald-100 text-emerald-800', completed: 'bg-emerald-100 text-emerald-800', submitted: 'bg-blue-100 text-blue-800', selection_submitted: 'bg-blue-100 text-blue-800', active: 'bg-emerald-100 text-emerald-800', pending: 'bg-amber-100 text-amber-800', pending_payment: 'bg-amber-100 text-amber-800', archived: 'bg-slate-100 text-slate-700' }; const labels: Record<string, string> = { verified: 'Terverifikasi', confirmed: 'Terkonfirmasi', completed: 'Selesai', submitted: 'Perlu diperiksa', selection_submitted: 'Pilihan terkirim', active: 'Aktif', pending: 'Menunggu pembayaran', pending_payment: 'Menunggu pembayaran', archived: 'Diarsipkan', expired: 'Kedaluwarsa', payment_review: 'Periksa pembayaran / jadwal', refunded: 'Refund — perlu diperiksa' }; return <span className={`inline-flex rounded-full px-2.5 py-1 text-[10px] font-bold uppercase ${styles[value] || 'bg-slate-100 text-slate-700'}`}>{labels[value] || value.replaceAll('_', ' ')}</span>; }
function Empty({ icon, title, text }: { icon: React.ReactNode; title: string; text: string }) { return <div className="rounded-2xl border border-dashed border-[var(--line)] bg-white p-12 text-center"><div className="mx-auto flex h-12 w-12 items-center justify-center rounded-2xl bg-[var(--surface2)] text-[var(--gold-dark)] [&>svg]:h-5 [&>svg]:w-5">{icon}</div><h3 className="mt-4 font-bold">{title}</h3><p className="mt-1 text-xs text-[var(--muted)]">{text}</p></div>; }
function DashboardSkeleton() { return <div className="mt-5 space-y-3">{[1, 2, 3].map(item => <div key={item} className="h-32 animate-pulse rounded-2xl border border-[var(--line)] bg-white" />)}</div>; }
function formatDate(value: string) { const date = new Date(`${value}T00:00:00`); return new Intl.DateTimeFormat('id-ID', { day: 'numeric', month: 'short', year: 'numeric' }).format(date); }

function PackageCard({ pkg, onEdit, onDelete, canMoveLeft, canMoveRight, onMoveLeft, onMoveRight }: { pkg: PackageItem; onEdit: () => void; onDelete: () => void; canMoveLeft?: boolean; canMoveRight?: boolean; onMoveLeft?: () => void; onMoveRight?: () => void }) {
  return (
    <article className="overflow-hidden rounded-2xl border border-[var(--line)] bg-white relative flex flex-col">
      <div className="absolute right-3 top-3 z-10 flex gap-2">
        {canMoveLeft && <button onClick={onMoveLeft} className="flex h-8 w-8 items-center justify-center rounded-full bg-white/90 text-gray-700 shadow-sm backdrop-blur transition hover:bg-gray-100 hover:text-gray-900" aria-label="Geser kiri"><ChevronLeft className="h-4 w-4" /></button>}
        {canMoveRight && <button onClick={onMoveRight} className="flex h-8 w-8 items-center justify-center rounded-full bg-white/90 text-gray-700 shadow-sm backdrop-blur transition hover:bg-gray-100 hover:text-gray-900" aria-label="Geser kanan"><ChevronRight className="h-4 w-4" /></button>}
        <button onClick={onEdit} className="flex h-8 w-8 items-center justify-center rounded-full bg-white/90 text-[var(--gold-dark)] shadow-sm backdrop-blur transition hover:bg-white" aria-label="Edit paket"><Edit2 className="h-4 w-4" /></button>
        <button onClick={onDelete} className="flex h-8 w-8 items-center justify-center rounded-full bg-white/90 text-red-600 shadow-sm backdrop-blur transition hover:bg-red-50 hover:text-red-700" aria-label="Hapus paket"><Trash className="h-4 w-4" /></button>
      </div>
      <div className="relative h-32 overflow-hidden bg-[var(--surface2)]">
        {pkg.image_path?.match(/\.(mp4|webm)$/i) ? (
          <video src={getImageUrl(pkg.image_path)} autoPlay loop muted playsInline className="absolute inset-0 h-full w-full object-cover" />
        ) : pkg.image_path ? (
          <img src={getImageUrl(pkg.image_path)} alt={pkg.name} className="absolute inset-0 h-full w-full object-cover" />
        ) : (
          <div className="flex h-full w-full items-center justify-center"><PackageIcon className="h-8 w-8 text-[var(--gold-dark)]" /></div>
        )}
      </div>
      <div className="flex flex-col p-5 flex-1">
        <div className="flex items-start justify-between gap-3">
          <div>
            <span className={`inline-flex rounded-full px-2.5 py-1 text-[10px] font-bold uppercase ${pkg.is_active ? 'bg-emerald-100 text-emerald-800' : 'bg-slate-100 text-slate-700'}`}>{pkg.is_active ? 'Aktif' : 'Tidak Aktif'}</span>
            <h2 className="mt-2 font-serif text-xl font-semibold leading-tight">{pkg.name}</h2>
            <p className="font-mono text-[10px] text-[var(--muted)]">{pkg.code}</p>
          </div>
          <strong className="text-sm text-[var(--gold-dark)] whitespace-nowrap">{formatRupiah(pkg.price)}</strong>
        </div>
        <p className="mt-3 text-xs text-[var(--muted)] line-clamp-2">{pkg.description}</p>
        <div className="mt-3 flex flex-wrap gap-1.5 text-[10px]">
          {pkg.promo_enabled && (pkg.promo_discount || 0) > 0 && (
            <span className="rounded-full bg-emerald-50 border border-emerald-200 px-2 py-0.5 font-bold text-emerald-700">
              Diskon {formatRupiah(pkg.promo_discount)} · Cashback {formatRupiah(pkg.referral_cashback || 0)}
            </span>
          )}
          {pkg.promo_enabled && (pkg.referral_extra_photos || 0) > 0 && (
            <span className="rounded-full bg-amber-50 border border-amber-200 px-2 py-0.5 font-bold text-amber-800">
              Referral +{pkg.referral_extra_photos} Foto Edit
            </span>
          )}
        </div>
      </div>
    </article>
  );
}

function CreatePackageModal({ form, setForm, creating, onClose, onSubmit }: { form: PackageItem; setForm: React.Dispatch<React.SetStateAction<any>>; creating: boolean; onClose: () => void; onSubmit: (event: FormEvent) => void }) {
  const [uploading, setUploading] = useState(false);
  const [localPreview, setLocalPreview] = useState('');
  const [uploadError, setUploadError] = useState('');
  const [cropSrc, setCropSrc] = useState('');
  const [pendingFileName, setPendingFileName] = useState('');
  const [trimSrc, setTrimSrc] = useState('');
  const [trimFileName, setTrimFileName] = useState('');
  const [trimFile, setTrimFile] = useState<File | null>(null);

  useEffect(() => {
    return () => {
      if (localPreview.startsWith('blob:')) URL.revokeObjectURL(localPreview);
      if (cropSrc.startsWith('blob:')) URL.revokeObjectURL(cropSrc);
      if (trimSrc.startsWith('blob:')) URL.revokeObjectURL(trimSrc);
    };
  }, [localPreview, cropSrc, trimSrc]);

  const handleImageChange = (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    
    if (file.type.startsWith('video/')) {
      // Open the VideoTrimmer preview instead of uploading directly
      setTrimFile(file);
      setTrimFileName(file.name);
      setTrimSrc(URL.createObjectURL(file));
    } else {
      setPendingFileName(file.name);
      const objectUrl = URL.createObjectURL(file);
      setCropSrc(objectUrl);
    }
    e.target.value = '';
  };

  const handleTrimConfirm = async (clippedFile: File) => {
    if (trimSrc.startsWith('blob:')) URL.revokeObjectURL(trimSrc);
    setTrimSrc('');
    setUploadError('');
    setUploading(true);
    try {
      const token = localStorage.getItem('kleiora_token') || '';
      const res = await uploadPackageImage(clippedFile, token);
      setForm((current: PackageItem) => ({ ...current, image_path: res.path }));
      setLocalPreview('');
    } catch (err) {
      setUploadError(err instanceof Error ? err.message : 'Gagal upload video');
    } finally {
      setUploading(false);
    }
  };

  const handleCropConfirm = async (croppedFile: File) => {
    setCropSrc('');
    const preview = URL.createObjectURL(croppedFile);
    setLocalPreview(preview);
    setUploadError('');
    setUploading(true);
    try {
      const token = localStorage.getItem('kleiora_token') || '';
      const res = await uploadPackageImage(croppedFile, token);
      setForm((current: PackageItem) => ({ ...current, image_path: res.path }));
    } catch (err) {
      setLocalPreview('');
      setUploadError(err instanceof Error ? err.message : 'Gagal upload gambar');
    } finally {
      setUploading(false);
    }
  };

  return (
    <>
      {cropSrc && (
        <ImageCropper
          imageSrc={cropSrc}
          aspect={3 / 2}
          title="Sesuaikan Foto Paket"
          fileName={pendingFileName}
          onCropConfirm={handleCropConfirm}
          onCancel={() => setCropSrc('')}
        />
      )}
      {trimSrc && trimFile && (
        <VideoTrimmer
          videoSrc={trimSrc}
          fileName={trimFileName}
          originalFile={trimFile}
          maxDuration={60}
          onConfirm={handleTrimConfirm}
          onCancel={() => { URL.revokeObjectURL(trimSrc); setTrimSrc(''); setTrimFile(null); }}
        />
      )}
      <div className="fixed inset-0 z-50 flex items-end justify-center overflow-hidden overscroll-none bg-black/60 p-0 backdrop-blur-sm sm:items-center sm:p-4" onMouseDown={event => event.target === event.currentTarget && onClose()}>
        <form onSubmit={onSubmit} className="max-h-[92vh] w-full overflow-y-auto overscroll-contain rounded-t-3xl bg-white p-6 shadow-2xl sm:max-w-2xl sm:rounded-3xl sm:p-8">
          <div className="flex items-start justify-between">
            <div>
              <p className="text-xs font-bold uppercase tracking-[.16em] text-[var(--gold-dark)]">Manajemen Paket</p>
              <h2 className="mt-1 font-serif text-3xl">{form.id ? 'Edit Paket' : 'Buat Paket Baru'}</h2>
            </div>
            <button type="button" onClick={onClose} disabled={creating || uploading} className="rounded-full border border-[var(--line)] p-2"><X className="h-4 w-4" /></button>
          </div>
          {uploadError && <div role="alert" className="mt-5 flex items-start justify-between gap-3 rounded-2xl border border-red-200 bg-red-50 p-4 text-xs leading-5 text-red-700"><span>{uploadError}</span><button type="button" onClick={() => setUploadError('')} aria-label="Tutup pesan"><X className="h-4 w-4" /></button></div>}
          
          <div className="mt-7 grid gap-4 sm:grid-cols-2">
            <Field label="Nama Paket"><input required value={form.name} onChange={e => setForm({ ...form, name: e.target.value })} className="admin-field" placeholder="Contoh: Personal Package" /></Field>
            <Field label="Kode Paket"><input required value={form.code} onChange={e => setForm({ ...form, code: e.target.value })} className="admin-field" placeholder="Contoh: personal-1" /></Field>
            
            <div className="sm:col-span-2 grid gap-4 sm:grid-cols-2">
              <Field label="Harga Makassar (Rp)"><NumberInput required value={form.price} onChange={val => setForm({ ...form, price: val })} placeholder="Contoh: 500.000" /></Field>
              <div>
                <Field label="Harga Luar Makassar (Rp)"><NumberInput value={(form as { price_out_of_town?: number }).price_out_of_town} onChange={val => setForm({ ...form, price_out_of_town: val } as typeof form)} placeholder="0" /></Field>
                <p className="mt-1 text-[11px] text-[var(--muted)]">Isi jika ada surcharge untuk klien di luar Makassar. Kosongkan atau isi 0 untuk menggunakan harga yang sama.</p>
              </div>
            </div>
            
            <div className="sm:col-span-2">
              <Field label="Deskripsi Singkat"><textarea required value={form.description} onChange={e => setForm({ ...form, description: e.target.value })} className="admin-field min-h-[80px]" placeholder="Penjelasan paket..." /></Field>
            </div>

            <div className="sm:col-span-2">
              <Field label="Label Durasi"><input required value={form.duration_label || ''} onChange={e => setForm({ ...form, duration_label: e.target.value })} className="admin-field" placeholder="Contoh: 30 menit, 1 jam, atau 1 jam 30 menit" /></Field>
            </div>
            
            <Field label="Jumlah Lokasi"><NumberInput required value={form.location_count} onChange={val => setForm({ ...form, location_count: val })} placeholder="1" /></Field>
            <Field label="Jumlah Foto Edit"><NumberInput required value={form.edited_photos} onChange={val => setForm({ ...form, edited_photos: val })} placeholder="0" /></Field>

            <div className="sm:col-span-2 rounded-xl border border-amber-200 bg-amber-50/50 p-4 space-y-3">
              <div className="flex items-center justify-between gap-3">
                <div>
                  <p className="text-xs font-bold uppercase tracking-wider text-amber-900">Pengaturan Promo Early Bird & Referral Paket Ini</p>
                  <p className="mt-0.5 text-[11px] text-amber-800">
                    Nyalakan saklar <strong>ON</strong> jika paket ini ikut program promo/referral. Isi <strong>0</strong> pada Diskon Pembeli jika paket ini hanya memberi bonus extra foto edit.
                  </p>
                </div>
                <ToggleSwitch
                  checked={Boolean(form.promo_enabled)}
                  onChange={val => setForm({ ...form, promo_enabled: val })}
                />
              </div>
              <div className="grid gap-3 sm:grid-cols-3">
                <Field label="Diskon Pembeli (Rp)">
                  <NumberInput
                    value={form.promo_discount || 0}
                    onChange={val => setForm({ ...form, promo_discount: val })}
                    placeholder="0"
                  />
                </Field>
                <Field label="Cashback Pengajak (Rp)">
                  <NumberInput
                    value={form.referral_cashback || 0}
                    onChange={val => setForm({ ...form, referral_cashback: val })}
                    placeholder="0"
                  />
                </Field>
                <Field label="Bonus Extra Edit Referral (File)">
                  <NumberInput
                    value={form.referral_extra_photos || 0}
                    onChange={val => setForm({ ...form, referral_extra_photos: val })}
                    placeholder="0"
                  />
                </Field>
              </div>
            </div>
            
            <div className="sm:col-span-2 p-4 border border-[var(--line)] rounded-xl bg-[var(--surface2)]">
              <Field label="Foto Paket (Rasio 3:2, Landscape)">
                <div className="flex items-center gap-4 mt-2">
                  {form.image_path || localPreview ? (
                    form.image_path?.match(/\.(mp4|webm)$/i) ? (
                      <video src={getImageUrl(form.image_path)} autoPlay loop muted playsInline className="h-16 w-24 object-cover rounded-lg border border-[var(--line)]" />
                    ) : (
                      <img src={localPreview || getImageUrl(form.image_path)} alt="Preview" className="h-16 w-24 object-cover rounded-lg border border-[var(--line)]" />
                    )
                  ) : (
                    <div className="h-16 w-24 flex items-center justify-center bg-white rounded-lg border border-dashed border-[var(--line)]"><ImageIcon className="h-6 w-6 text-slate-300"/></div>
                  )}
                  <div className="flex-1">
                    <label className="btn-secondary inline-flex items-center gap-2 px-4 py-2 text-xs cursor-pointer">
                      {uploading ? <Loader2 className="h-4 w-4 animate-spin" /> : <UploadCloud className="h-4 w-4" />}
                      {uploading ? 'Mengupload...' : 'Pilih File (Foto / Video Maks 60s)'}
                      <input type="file" accept="image/jpeg,image/png,image/webp,video/mp4,video/webm" className="hidden" onChange={handleImageChange} disabled={uploading || !!cropSrc || !!trimSrc} />
                    </label>
                    <p className="mt-1 text-[10px] text-[var(--muted)]">Video maks 60s, pilih klip 10s via editor. Foto melalui editor crop.</p>
                  </div>
                </div>
              </Field>
            </div>
            
            <div className="sm:col-span-2 flex items-center gap-2 mt-2">
              <input type="checkbox" id="is_active" checked={form.is_active} onChange={e => setForm({ ...form, is_active: e.target.checked })} className="h-4 w-4 rounded border-gray-300 text-[var(--gold)] focus:ring-[var(--gold)]" />
              <label htmlFor="is_active" className="text-sm font-bold text-gray-700">Aktifkan paket ini (Tampil di publik)</label>
            </div>
          </div>

          <div className="mt-7 flex gap-3">
            <button type="button" onClick={onClose} disabled={creating || uploading} className="btn-secondary flex-1 px-5 py-3.5 text-sm">Batal</button>
            <button disabled={creating || uploading} className="btn-primary flex-[1.5] px-5 py-3.5 text-sm disabled:opacity-50">
              {creating ? <Loader2 className="h-4 w-4 animate-spin" /> : <Check className="h-4 w-4" />}
              {creating ? 'Menyimpan...' : 'Simpan Paket'}
            </button>
          </div>
        </form>
      </div>
    </>
  );
}

function PortfolioCard({ portfolio, onEdit, onDelete }: { portfolio: PortfolioItem; onEdit: () => void; onDelete: () => void }) {
  return (
    <div className="group relative overflow-hidden rounded-2xl border border-[var(--line)] bg-white">
      <div className="absolute right-3 top-3 z-10 flex gap-2 opacity-0 transition-opacity group-hover:opacity-100">
        <button onClick={onEdit} className="flex h-8 w-8 items-center justify-center rounded-full bg-white/90 text-[var(--gold-dark)] shadow-sm backdrop-blur transition hover:bg-white" aria-label="Edit portofolio"><Edit2 className="h-4 w-4" /></button>
        <button onClick={onDelete} className="flex h-8 w-8 items-center justify-center rounded-full bg-white/90 text-red-600 shadow-sm backdrop-blur transition hover:bg-red-50 hover:text-red-700" aria-label="Hapus portofolio"><Trash className="h-4 w-4" /></button>
      </div>
      <div className="aspect-[3/4] w-full bg-[var(--surface2)]">
        {portfolio.image_path ? (
          portfolio.image_path.match(/\.(mp4|webm)$/i) ? (
            <video src={getImageUrl(portfolio.image_path)} autoPlay loop muted playsInline className="h-full w-full object-cover" />
          ) : (
            <img src={getImageUrl(portfolio.image_path)} alt={portfolio.title || 'Portfolio'} className="h-full w-full object-cover" loading="lazy" />
          )
        ) : (
          <div className="flex h-full w-full items-center justify-center"><ImageIcon className="h-8 w-8 text-slate-300" /></div>
        )}
      </div>
      <div className="absolute bottom-0 left-0 right-0 bg-gradient-to-t from-black/80 to-transparent p-4 pt-12">
        <div className="flex items-center justify-between">
          <h3 className="text-sm font-semibold text-white line-clamp-1">{portfolio.title || 'Tanpa Judul'}</h3>
          <span className={`flex h-2 w-2 rounded-full ${portfolio.is_active ? 'bg-emerald-400' : 'bg-slate-400'}`} title={portfolio.is_active ? 'Aktif' : 'Disembunyikan'} />
        </div>
      </div>
    </div>
  );
}

function CreatePortfolioModal({ form, setForm, creating, onClose, onSubmit }: { form: PortfolioItem; setForm: React.Dispatch<React.SetStateAction<any>>; creating: boolean; onClose: () => void; onSubmit: (event: FormEvent) => void }) {
  const [uploading, setUploading] = useState(false);
  const [uploadError, setUploadError] = useState('');
  // Queue of files to crop (for multi-upload)
  const [cropQueue, setCropQueue] = useState<{ src: string; name: string }[]>([]);
  // Use ref instead of state to avoid stale closure when accumulating paths
  const accumulatedPathsRef = useRef<string[]>([]);
  const [trimSrc, setTrimSrc] = useState('');
  const [trimFileName, setTrimFileName] = useState('');
  const [trimFile, setTrimFile] = useState<File | null>(null);

  // Cleanup blob URLs on unmount
  useEffect(() => {
    return () => {
      cropQueue.forEach(item => { if (item.src.startsWith('blob:')) URL.revokeObjectURL(item.src); });
    };
  // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const handleImageChange = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const files = e.target.files;
    if (!files || files.length === 0) return;
    
    // For videos, open the VideoTrimmer (only single file allowed for video)
    const videoFiles = Array.from(files).filter(f => f.type.startsWith('video/'));
    if (videoFiles.length > 0) {
      // Take the first video only
      const f = videoFiles[0];
      setTrimFile(f);
      setTrimFileName(f.name);
      setTrimSrc(URL.createObjectURL(f));
      e.target.value = '';
      return;
    }
    
    // For images: add to crop queue
    const imageQueue = Array.from(files).map(f => ({ src: URL.createObjectURL(f), name: f.name }));
    accumulatedPathsRef.current = [];
    setCropQueue(imageQueue);
    e.target.value = '';
  };

  const handleTrimConfirm = async (clippedFile: File) => {
    if (trimSrc.startsWith('blob:')) URL.revokeObjectURL(trimSrc);
    setTrimSrc('');
    setUploading(true);
    setUploadError('');
    try {
      const token = localStorage.getItem('kleiora_token') || '';
      const res = await uploadPortfolioImage(clippedFile, token);
      setForm((prev: PortfolioItem) => ({ ...prev, image_path: res.path }));
    } catch (err) {
      setUploadError(err instanceof Error ? err.message : 'Gagal upload video.');
    } finally {
      setUploading(false);
    }
  };

  const handleCropConfirm = async (croppedFile: File) => {
    // Remove the first item from the queue
    const current = cropQueue[0];
    if (current?.src.startsWith('blob:')) URL.revokeObjectURL(current.src);
    const remaining = cropQueue.slice(1);
    setCropQueue(remaining);

    setUploading(true);
    setUploadError('');
    try {
      const options = {
        maxSizeMB: 1,
        maxWidthOrHeight: 1920,
        useWebWorker: true,
      };
      const compressedFile = await imageCompression(croppedFile, options);
      const token = localStorage.getItem('kleiora_token') || '';
      const res = await uploadPortfolioImage(compressedFile, token);
      // Push to ref — always fresh, no stale closure
      accumulatedPathsRef.current = [...accumulatedPathsRef.current, res.path];
      // If no more in queue, commit all paths to form
      if (remaining.length === 0) {
        setForm((prev: PortfolioItem) => ({ ...prev, image_path: accumulatedPathsRef.current.join(',') }));
        accumulatedPathsRef.current = [];
      }
    } catch (err) {
      setUploadError(err instanceof Error ? err.message : 'Gagal upload gambar');
      // Clear queue on error
      setCropQueue([]);
      accumulatedPathsRef.current = [];
    } finally {
      setUploading(false);
    }
  };

  const handleCropCancel = () => {
    // Cancel entire queue
    cropQueue.forEach(item => { if (item.src.startsWith('blob:')) URL.revokeObjectURL(item.src); });
    setCropQueue([]);
    accumulatedPathsRef.current = [];
  };

  const imagePaths = form.image_path ? form.image_path.split(',') : [];
  const currentCrop = cropQueue[0];

  return (
    <>
      {currentCrop && (
        <ImageCropper
          imageSrc={currentCrop.src}
          aspect={3 / 4}
          title={cropQueue.length > 1 ? `Sesuaikan Foto (${cropQueue.length} tersisa)` : 'Sesuaikan Foto Portofolio'}
          fileName={currentCrop.name}
          onCropConfirm={handleCropConfirm}
          onCancel={handleCropCancel}
        />
      )}
      {trimSrc && trimFile && (
        <VideoTrimmer
          videoSrc={trimSrc}
          fileName={trimFileName}
          originalFile={trimFile}
          maxDuration={60}
          onConfirm={handleTrimConfirm}
          onCancel={() => { URL.revokeObjectURL(trimSrc); setTrimSrc(''); setTrimFile(null); }}
        />
      )}
      <div className="fixed inset-0 z-50 flex items-end justify-center overflow-hidden overscroll-none bg-black/60 p-0 backdrop-blur-sm sm:items-center sm:p-4" onMouseDown={event => event.target === event.currentTarget && onClose()}>
        <form onSubmit={onSubmit} className="max-h-[92vh] w-full overflow-y-auto overscroll-contain rounded-t-3xl bg-white p-6 shadow-2xl sm:max-w-md sm:rounded-3xl sm:p-8">
          <div className="flex items-start justify-between">
            <div>
              <p className="text-xs font-bold uppercase tracking-[.16em] text-[var(--gold-dark)]">Manajemen Portofolio</p>
              <h2 className="mt-1 font-serif text-3xl">{form.id ? 'Edit Media' : 'Upload Media Baru'}</h2>
            </div>
            <button type="button" onClick={onClose} disabled={creating || uploading} className="rounded-full border border-[var(--line)] p-2"><X className="h-4 w-4" /></button>
          </div>
          {uploadError && <div role="alert" className="mt-5 flex items-start justify-between gap-3 rounded-2xl border border-red-200 bg-red-50 p-4 text-xs leading-5 text-red-700"><span>{uploadError}</span><button type="button" onClick={() => setUploadError('')} aria-label="Tutup pesan"><X className="h-4 w-4" /></button></div>}
          
          <div className="mt-7 space-y-4">
            <div className="p-4 border border-[var(--line)] rounded-xl bg-[var(--surface2)]">
              <Field label="Foto / Video Portofolio (Foto: Rasio 3:4 · Video: maks 10s)">
                <div className="mt-2 flex flex-col items-center gap-4">
                  {imagePaths.length > 0 ? (
                    <div className="flex flex-wrap justify-center gap-2">
                      {imagePaths.map((p, i) => (
                        p.match(/\.(mp4|webm)$/i) ? (
                          <video key={i} src={getImageUrl(p)} autoPlay loop muted playsInline className="h-40 w-32 object-cover rounded-lg border border-[var(--line)] shadow-sm" />
                        ) : (
                          <img key={i} src={getImageUrl(p)} alt="Preview" className="h-40 w-32 object-cover rounded-lg border border-[var(--line)] shadow-sm" />
                        )
                      ))}
                    </div>
                  ) : (
                    <div className="h-40 w-32 flex items-center justify-center bg-white rounded-lg border border-dashed border-[var(--line)]"><ImageIcon className="h-8 w-8 text-slate-300"/></div>
                  )}
                  <div className="w-full">
                    <label className="btn-secondary flex w-full items-center justify-center gap-2 px-4 py-2.5 text-xs cursor-pointer">
                      {uploading ? <Loader2 className="h-4 w-4 animate-spin" /> : <UploadCloud className="h-4 w-4" />}
                      {uploading ? 'Mengupload...' : (form.id ? 'Pilih & Crop Gambar' : 'Pilih Gambar (Bisa Banyak sekaligus)')}
                      <input type="file" accept="image/jpeg,image/png,image/webp,video/mp4,video/webm" multiple={!form.id} className="hidden" onChange={handleImageChange} disabled={uploading || cropQueue.length > 0} />
                    </label>
                    <p className="mt-2 text-center text-[10px] text-[var(--muted)]">Video maks 60s → pilih klip 10s via editor. Foto akan dicrop.</p>
                  </div>
                </div>
              </Field>
            </div>
            
            <Field label="Judul/Keterangan (Opsional)"><input value={form.title || ''} onChange={e => setForm({ ...form, title: e.target.value })} className="admin-field" placeholder="Contoh: Graduation Session" /></Field>
            
            <div className="grid grid-cols-2 gap-4">
              <Field label="Urutan Tampil (Sort)"><NumberInput value={form.sort_order} onChange={val => setForm({ ...form, sort_order: val })} placeholder="0" /></Field>
              <div className="flex flex-col justify-end pb-3">
                <div className="flex items-center gap-2">
                  <input type="checkbox" id="port_is_active" checked={form.is_active} onChange={e => setForm({ ...form, is_active: e.target.checked })} className="h-4 w-4 rounded border-gray-300 text-[var(--gold)] focus:ring-[var(--gold)]" />
                  <label htmlFor="port_is_active" className="text-sm font-bold text-gray-700">Tampilkan foto</label>
                </div>
              </div>
            </div>
          </div>

          <div className="mt-7 flex gap-3">
            <button type="button" onClick={onClose} disabled={creating || uploading} className="btn-secondary flex-1 px-5 py-3.5 text-sm">Batal</button>
            <button disabled={creating || uploading || !form.image_path} className="btn-primary flex-1 px-5 py-3.5 text-sm disabled:opacity-50">
              {creating ? <Loader2 className="h-4 w-4 animate-spin" /> : <Check className="h-4 w-4" />}
              {creating ? 'Menyimpan...' : 'Simpan Foto'}
            </button>
          </div>
        </form>
      </div>
    </>
  );
}

function ToggleSwitch({
  checked,
  onChange,
  disabled = false,
}: {
  checked: boolean;
  onChange: (checked: boolean) => void;
  disabled?: boolean;
}) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      disabled={disabled}
      onClick={() => onChange(!checked)}
      className={`relative inline-flex h-7 w-14 shrink-0 items-center rounded-full border transition-colors duration-200 focus:outline-none disabled:opacity-50 ${
        checked
          ? 'border-emerald-600 bg-emerald-600'
          : 'border-slate-300 bg-slate-200'
      }`}
    >
      <span
        className={`pointer-events-none absolute text-[9px] font-extrabold uppercase tracking-wider ${
          checked ? 'left-2 text-white' : 'right-1.5 text-slate-600'
        }`}
      >
        {checked ? 'ON' : 'OFF'}
      </span>
      <span
        className={`pointer-events-none inline-block h-5 w-5 transform rounded-full bg-white shadow-sm transition-transform duration-200 ${
          checked ? 'translate-x-7' : 'translate-x-1'
        }`}
      />
    </button>
  );
}

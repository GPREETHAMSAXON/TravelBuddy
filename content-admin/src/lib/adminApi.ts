import { accessTokenNow, apiBaseUrl, refreshTokens } from '@/lib/supabase';
import type { BuddyPreference, TravelPlan } from '@/lib/adminData';

export type AccountStatus = 'active' | 'inactive' | 'suspended';
export type VerificationStatus = 'pending' | 'verified' | 'rejected';
export type RequestStatus = 'pending' | 'accepted' | 'rejected' | 'cancelled' | 'completed';

export interface AppUser {
  uid: string;
  full_name: string;
  email: string | null;
  phone_number: string | null;
  avatar_url: string | null;
  providers: string[];
  account_status: AccountStatus;
  created_at: string;
  last_sign_in_at: string | null;
}

export interface Traveller extends AppUser {
  email_verified: boolean;
  nationality: string | null;
  gender: string | null;
  date_of_birth: string | null;
  supabase_user_id: string | null;
}

export interface LocalBuddy {
  id: string;
  firebase_uid: string | null;
  full_name: string;
  email: string;
  phone_number: string | null;
  avatar_url: string | null;
  city: string | null;
  state: string | null;
  country: string;
  areas_covered: string[];
  languages: string[];
  interests: string[];
  guide_experience: string | null;
  about: string | null;
  verification_status: VerificationStatus;
  verification_note: string | null;
  verified_at: string | null;
  account_status: AccountStatus;
  created_at: string;
  updated_at: string;
}

export interface DestinationImage {
  path: string;
  url: string;
}

export interface Destination {
  id: string;
  name: string;
  description: string;
  state: string;
  city: string;
  country: string;
  latitude: number;
  longitude: number;
  images: DestinationImage[];
  /** The name of one of the map tags. */
  category: string;
  subtitle: string | null;
  rating_label: string | null;
  duration_label: string | null;
  distance_label: string | null;
  adult_price: number | null;
  child_price: number | null;
  best_season: string | null;
  estimated_budget: number | null;
  is_featured: boolean;
  is_active: boolean;
  created_at: string;
  updated_at: string;
}

export interface PlaceTag {
  id: string;
  name: string;
  sort_order: number;
  is_active: boolean;
  places: number;
}

export interface Hotel {
  id: string;
  name: string;
  address: string | null;
  city: string;
  latitude: number;
  longitude: number;
  description: string | null;
  phone: string | null;
  website: string | null;
  price_per_night: number | null;
  rating_label: string | null;
  amenities: string[];
  images: DestinationImage[];
  is_active: boolean;
  created_at: string;
  updated_at: string;
}

export interface ReelFact {
  /** A name from lib/factIcons.ts. */
  icon: string;
  label: string;
  value: string;
}

export interface Reel {
  id: string;
  title: string;
  location: string;
  description: string;
  image_path: string;
  image_url: string;
  video_path: string | null;
  video_url: string | null;
  tags: string[];
  facts: ReelFact[];
  highlights: string[];
  tips: string[];
  is_active: boolean;
  starts_at: string | null;
  ends_at: string | null;
}

export interface ContentSection {
  key: string;
  screen: string;
  title: string;
  is_visible: boolean;
  sort_order: number;
}

export interface ContentItem {
  id: string;
  placement: string;
  title: string;
  subtitle: string | null;
  badge_text: string | null;
  caption: string | null;
  slogan: string | null;
  distance_label: string | null;
  rating_label: string | null;
  duration_label: string | null;
  adult_price: number | null;
  child_price: number | null;
  tags: string[];
  /** Empty for a category without a picture. */
  image_url: string;
  storage_path: string | null;
  icon: string | null;
  color: string | null;
  link: string | null;
  is_active: boolean;
  starts_at: string | null;
  ends_at: string | null;
}

export interface AppContent {
  sections: ContentSection[];
  items: ContentItem[];
}

export interface BuddyRequest {
  id: string;
  request_code: string;
  traveller_id: string;
  traveller_name: string;
  traveller_email: string | null;
  traveller_phone: string | null;
  buddy_id: string;
  buddy_name: string;
  buddy_email: string;
  buddy_phone: string | null;
  destination_id: string;
  destination_name: string;
  destination_city: string;
  destination_state: string;
  latitude: number;
  longitude: number;
  start_date: string;
  end_date: string;
  group_size: number;
  message: string | null;
  status: RequestStatus;
  responded_at: string | null;
  closed_at: string | null;
  created_at: string;
  updated_at: string;
}

export interface RequestHistoryEntry {
  id: number;
  from_status: RequestStatus | null;
  to_status: RequestStatus;
  note: string | null;
  created_at: string;
}

export interface TravelPlanRow extends TravelPlan {
  traveller_name: string | null;
  traveller_email: string | null;
}

export interface TravellerDetails {
  profile: Traveller;
  preference: BuddyPreference | null;
  travelPlans: TravelPlan[];
  requests: BuddyRequest[];
}

export interface BuddyDetails {
  profile: LocalBuddy;
  requests: BuddyRequest[];
}

export interface RequestDetails {
  request: BuddyRequest;
  history: RequestHistoryEntry[];
}

export interface TripBooking {
  id: string;
  booking_code: string;
  user_uid: string;
  contact_name: string;
  contact_email: string;
  contact_phone: string;
  title: string;
  subtitle: string | null;
  image: string | null;
  date_label: string;
  start_date: string | null;
  end_date: string | null;
  timeslot: string | null;
  adults: number;
  children: number;
  infants: number;
  travellers: { type: string; name: string }[];
  addons: string[];
  amount: number;
  discount: number;
  total: number;
  promo_code: string | null;
  payment_method: string;
  payment_status: 'not_collected' | 'paid';
  timing: 'upcoming' | 'past' | 'undated';
  created_at: string;
}

export type SosStatus = 'active' | 'acknowledged' | 'resolved' | 'cancelled';

export interface SosAlert {
  id: string;
  alert_code: string;
  user_uid: string;
  person_name: string;
  person_email: string | null;
  person_phone: string | null;
  emergency_contact_name: string | null;
  emergency_contact_phone: string | null;
  latitude: number | null;
  longitude: number | null;
  accuracy_m: number | null;
  located_at: string | null;
  status: SosStatus;
  note: string | null;
  acknowledged_at: string | null;
  closed_at: string | null;
  last_seen_at: string;
  created_at: string;
}

export interface AdminStats {
  travellers: number;
  activeTravellers: number;
  newTravellers: number;
  buddies: number;
  verifiedBuddies: number;
  pendingBuddies: number;
  requests: number;
  pendingRequests: number;
  acceptedRequests: number;
  completedRequests: number;
  destinations: number;
  activeDestinations: number;
  featuredDestinations: number;
  plans: number;
  planTravellers: number;
  flexiblePlans: number;
  activeUsers: number;
  unassignedUsers: number;
  sosAlerts: number;
  activeSos: number;
  acknowledgedSos: number;
  bookings: number;
  upcomingBookings: number;
  bookingTravellers: number;
}

export interface SeriesPoint {
  from: string;
  to: string;
  requests: number;
  travellers: number;
  buddies: number;
}

export interface DashboardData {
  stats: AdminStats;
  series: SeriesPoint[];
  preferences: { dimension: 'gender' | 'interests' | 'languages'; label: string; count: number }[];
  activity: { kind: 'traveller' | 'buddy' | 'request'; title: string; status: string; at: string }[];
  topDestinations: { id: string; name: string; image_url: string | null; requests: number }[];
}

export type MealSlot = 'breakfast' | 'lunch' | 'snacks' | 'dinner';

/** A discount or deal for meal-time notifications and campaigns. */
export interface Offer {
  id: string;
  title: string;
  body: string;
  discount_label: string | null;
  code: string | null;
  image_path: string | null;
  image_url: string | null;
  link: string | null;
  city: string | null;
  slots: MealSlot[];
  starts_at: string | null;
  ends_at: string | null;
  is_active: boolean;
  created_at: string;
  updated_at: string;
}

export interface NotificationButtonDef {
  id: string;
  title: string;
  link?: string;
}

export interface Audience {
  roles?: ('traveller' | 'buddy')[];
  locales?: ('en' | 'hi' | 'te')[];
  interests?: string[];
  hasWishlist?: boolean;
  joinedWithinDays?: number;
  noTripForDays?: number;
}

export type CampaignStatus = 'draft' | 'scheduled' | 'sending' | 'sent' | 'cancelled';

/** A push notification sent to an audience, now or later. */
export interface Campaign {
  id: string;
  title: string;
  body: string;
  category: 'offers' | 'announcement';
  image_path: string | null;
  image_url: string | null;
  link: string | null;
  actions: NotificationButtonDef[];
  audience: Audience;
  offer_id: string | null;
  status: CampaignStatus;
  send_at: string | null;
  sent_at: string | null;
  targeted: number;
  created_at: string;
  stats?: { sent: number; opened: number; tapped: number };
}

/** How meal-time ideas run, and today's results. */
export interface Engagement {
  meal_ideas: boolean;
  slots: Record<MealSlot, string>;
  daily_cap: number;
  updated_at: string;
  today: { kind: 'meal' | 'campaign' | 'reminder'; sent: number; opened: number; tapped: number }[];
  users_with_phones: number;
  opted_out: number;
}

export interface Page<T> {
  rows: T[];
  total: number;
  page: number;
  pageSize: number;
}

export class ApiError extends Error {
  constructor(message: string, readonly status: number, readonly fields: Record<string, string> = {}) {
    super(message);
  }
}

// The panel's server is the TravelBuddy API (/v1/panel/*, internal/panel in
// the Go backend), with the same routes and replies as the original
// Supabase function. A 401 gets one retry with a fresh token.
async function send<T>(method: string, path: string, body?: unknown, retried = false): Promise<T> {
  const token = await accessTokenNow();
  if (!token) throw new ApiError('Your session has expired. Sign in again.', 401);

  const isForm = body instanceof FormData;
  let response: Response;
  try {
    response = await fetch(`${apiBaseUrl}/v1/panel${path}`, {
      method,
      headers: {
        Authorization: `Bearer ${token}`,
        ...(body !== undefined && !isForm ? { 'Content-Type': 'application/json' } : {}),
      },
      body: body === undefined ? undefined : isForm ? body : JSON.stringify(body),
    });
  } catch {
    throw new ApiError('Could not reach the TravelBuddy server. Check your connection and try again.', 0);
  }

  if (response.status === 401 && !retried && (await refreshTokens())) {
    return send<T>(method, path, body, true);
  }
  const payload = await response.json().catch(() => null);
  if (!response.ok) {
    const error = payload?.error;
    throw new ApiError(
      error?.message ?? payload?.detail ?? payload?.message ?? `The server returned an error (${response.status}).`,
      response.status,
      error?.fields,
    );
  }
  return payload as T;
}

function uploadImage(path: string, file: File) {
  const form = new FormData();
  form.append('file', file);
  return send<DestinationImage>('POST', path, form);
}

/** Sends a video straight to storage, using a one-time link from the server. Returns its path. */
async function uploadReelVideo(file: File): Promise<string> {
  const link = await send<{ path: string; url: string; method: string; headers: Record<string, string> }>(
    'POST', '/reels/videos', { size: file.size },
  );
  let response: Response;
  try {
    response = await fetch(link.url, { method: link.method || 'PUT', headers: link.headers, body: file });
  } catch {
    throw new ApiError('The video could not be uploaded. Check your connection and try again.', 0);
  }
  if (!response.ok) throw new ApiError(`The video could not be uploaded (${response.status}).`, response.status);
  return link.path;
}

export const api = {
  get: <T>(path: string, params: Record<string, string | number> = {}) => {
    const query = new URLSearchParams(
      Object.entries(params).filter(([, value]) => value !== '').map(([key, value]) => [key, String(value)]),
    ).toString();
    return send<T>('GET', query ? `${path}?${query}` : path);
  },
  post: <T>(path: string, body: unknown) => send<T>('POST', path, body),
  patch: <T>(path: string, body: unknown) => send<T>('PATCH', path, body),
  remove: (path: string) => send<{ deleted: true }>('DELETE', path),
  uploadDestinationImage: (file: File) => uploadImage('/destinations/images', file),
  uploadHotelImage: (file: File) => uploadImage('/hotels/images', file),
  uploadReelImage: (file: File) => uploadImage('/reels/images', file),
  uploadReelVideo,
  uploadContentImage: (file: File) => uploadImage('/content/images', file),
  uploadOfferImage: (file: File) => uploadImage('/offers/images', file),
  uploadCampaignImage: (file: File) => uploadImage('/campaigns/images', file),
};

export const errorMessage = (error: unknown) =>
  error instanceof Error ? error.message : 'Something went wrong. Try again.';

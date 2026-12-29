import 'package:flutter/material.dart';

/// The app's language: English, Hindi or Telugu.
///
/// The server translates its own content (places, experiences, notifications,
/// assistant replies) from the Accept-Language header; [tr] covers the app's
/// navigation and common labels. Screens not yet translated stay in English.
class AppLocale {
  static const supported = [Locale('en'), Locale('hi'), Locale('te')];

  static const names = {'en': 'English', 'hi': 'हिन्दी', 'te': 'తెలుగు'};

  static final ValueNotifier<Locale> current = ValueNotifier(const Locale('en'));

  static String get code => current.value.languageCode;

  static void set(String code) {
    if (!names.containsKey(code)) code = 'en';
    if (current.value.languageCode != code) current.value = Locale(code);
  }
}

const Map<String, Map<String, String>> _strings = {
  // Navigation
  'home': {'hi': 'होम', 'te': 'హోమ్'},
  'wishlist': {'hi': 'पसंदीदा', 'te': 'ఇష్టాలు'},
  'buddies': {'hi': 'बडीज़', 'te': 'బడ్డీలు'},
  'profile': {'hi': 'प्रोफ़ाइल', 'te': 'ప్రొఫైల్'},
  'bookings': {'hi': 'बुकिंग', 'te': 'బుకింగ్‌లు'},
  'messages': {'hi': 'संदेश', 'te': 'సందేశాలు'},
  'account': {'hi': 'खाता', 'te': 'ఖాతా'},
  'safety': {'hi': 'सुरक्षा', 'te': 'భద్రత'},
  // Home
  'search_destinations': {'hi': 'जगहें खोजें…', 'te': 'ప్రదేశాలు వెతకండి…'},
  'ask_ai': {'hi': 'AI से पूछें', 'te': 'AI ని అడగండి'},
  'near_me': {'hi': 'मेरे पास', 'te': 'నా దగ్గర'},
  'my_trips': {'hi': 'मेरी यात्राएँ', 'te': 'నా ప్రయాణాలు'},
  'reels': {'hi': 'रील्स', 'te': 'రీల్స్'},
  'explore_map': {'hi': 'नक्शा देखें', 'te': 'మ్యాప్'},
  'plan_trip': {'hi': 'यात्रा योजना', 'te': 'ట్రిప్ ప్లాన్'},
  'explore': {'hi': 'घूमें', 'te': 'అన్వేషించండి'},
  'hotels': {'hi': 'होटल', 'te': 'హోటళ్లు'},
  'transport': {'hi': 'यातायात', 'te': 'రవాణా'},
  'car_rentals': {'hi': 'कार किराया', 'te': 'కారు అద్దె'},
  'all': {'hi': 'सभी', 'te': 'అన్నీ'},
  'featured_experiences': {'hi': 'ख़ास अनुभव', 'te': 'ప్రత్యేక అనుభవాలు'},
  'trending_destinations': {'hi': 'लोकप्रिय जगहें', 'te': 'ట్రెండింగ్ ప్రదేశాలు'},
  'picked_for_you': {'hi': 'आपके लिए चुनी गई', 'te': 'మీ కోసం ఎంపిక'},
  'popular_now': {'hi': 'अभी लोकप्रिय', 'te': 'ఇప్పుడు ప్రాచుర్యం'},
  'see_all': {'hi': 'सब देखें', 'te': 'అన్నీ చూడండి'},
  // Actions
  'add_to_trip': {'hi': 'यात्रा में जोड़ें', 'te': 'ప్రయాణంలో చేర్చండి'},
  'request_trip': {'hi': 'यात्रा का अनुरोध करें', 'te': 'ప్రయాణం అభ్యర్థించండి'},
  'try_again': {'hi': 'फिर कोशिश करें', 'te': 'మళ్లీ ప్రయత్నించండి'},
  'save': {'hi': 'सहेजें', 'te': 'సేవ్ చేయండి'},
  'cancel': {'hi': 'रद्द करें', 'te': 'రద్దు చేయండి'},
  // Safety
  'sos_on': {'hi': 'SOS चालू है', 'te': 'SOS ఆన్‌లో ఉంది'},
  'im_safe': {'hi': 'मैं सुरक्षित हूँ', 'te': 'నేను సురక్షితంగా ఉన్నాను'},
  'call': {'hi': 'कॉल करें', 'te': 'కాల్ చేయండి'},
  'hold_for_sos': {'hi': 'SOS के लिए 1.5 सेकंड दबाए रखें', 'te': 'SOS కోసం 1.5 సెకన్లు నొక్కి ఉంచండి'},
  'emergency_contacts': {'hi': 'आपातकालीन संपर्क', 'te': 'అత్యవసర పరిచయాలు'},
  // Account
  'language': {'hi': 'भाषा', 'te': 'భాష'},
  'sign_out': {'hi': 'साइन आउट', 'te': 'సైన్ అవుట్'},
  'terms': {'hi': 'शर्तें', 'te': 'నిబంధనలు'},
  'privacy': {'hi': 'गोपनीयता नीति', 'te': 'గోప్యతా విధానం'},
  'grievance': {'hi': 'शिकायत अधिकारी', 'te': 'ఫిర్యాదు అధికారి'},
};

const Map<String, String> _english = {
  'home': 'Home',
  'wishlist': 'Wishlist',
  'buddies': 'Buddies',
  'profile': 'Profile',
  'bookings': 'Bookings',
  'messages': 'Messages',
  'account': 'Account',
  'safety': 'Safety',
  'search_destinations': 'Search destinations…',
  'ask_ai': 'Ask AI',
  'near_me': 'Near me',
  'my_trips': 'My trips',
  'reels': 'Reels',
  'explore_map': 'Explore map',
  'plan_trip': 'Plan a trip',
  'explore': 'Explore',
  'hotels': 'Hotels',
  'transport': 'Transport',
  'car_rentals': 'Car Rentals',
  'all': 'All',
  'featured_experiences': 'Featured Experiences',
  'trending_destinations': 'Trending Destinations',
  'picked_for_you': 'Picked For You',
  'popular_now': 'Popular Right Now',
  'see_all': 'See all',
  'add_to_trip': 'Add to trip',
  'request_trip': 'Request a trip',
  'try_again': 'Try again',
  'save': 'Save',
  'cancel': 'Cancel',
  'sos_on': 'SOS is on',
  'im_safe': "I'm safe",
  'call': 'Call',
  'hold_for_sos': 'Hold for 1.5 seconds',
  'emergency_contacts': 'Emergency contacts',
  'language': 'Language',
  'sign_out': 'Sign out',
  'terms': 'Terms of use',
  'privacy': 'Privacy policy',
  'grievance': 'Grievance officer',
};

/// The label for [key] in the app's language (English if missing).
String tr(String key) {
  final code = AppLocale.code;
  if (code != 'en') {
    final t = _strings[key]?[code];
    if (t != null) return t;
  }
  return _english[key] ?? key;
}

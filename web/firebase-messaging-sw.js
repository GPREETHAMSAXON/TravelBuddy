// Shows TravelBuddy notifications while the website is closed or in the
// background. Firebase Messaging registers this file by name.
//
// firebase-config.js is written at build time from web/firebase-web.json
// (.github/workflows/web.yml). Until the web app is registered in Firebase
// it sets nothing, and this worker does nothing.
importScripts('/firebase-config.js');

if (self.TB_FIREBASE && self.TB_FIREBASE.apiKey) {
  importScripts('/vendor/firebase-13.5.1/firebase-app-compat.js');
  importScripts('/vendor/firebase-13.5.1/firebase-messaging-compat.js');
  firebase.initializeApp(self.TB_FIREBASE);
  const messaging = firebase.messaging();

  // The server sends a "webpush" notification, which the browser shows by
  // itself. Data-only messages (and the app's tb_* fields) are drawn here.
  messaging.onBackgroundMessage((payload) => {
    if (payload.notification) return;
    const d = payload.data || {};
    if (!d.tb_title) return;
    self.registration.showNotification(d.tb_title, {
      body: d.tb_body || '',
      icon: '/icons/Icon-192.png',
      image: d.tb_image || undefined,
      tag: d.tb_id || undefined,
      data: { link: '/' },
    });
  });
}

// A tap opens the website (or brings an open tab forward).
self.addEventListener('notificationclick', (event) => {
  const link = (event.notification.data && event.notification.data.link) || '/';
  event.notification.close();
  event.waitUntil(
    clients.matchAll({ type: 'window', includeUncontrolled: true }).then((tabs) => {
      for (const tab of tabs) {
        if ('focus' in tab) return tab.focus();
      }
      return clients.openWindow(link);
    }),
  );
});

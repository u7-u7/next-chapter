// Never display job, employer, account or schedule details on a lock screen.
self.addEventListener('push', event => {
  event.waitUntil(self.registration.showNotification('下一程', {
    body: '有新的求职提醒，打开工作区查看。',
    icon: '/chapter-192.png',
    tag: 'next-chapter-notices',
  }))
})

self.addEventListener('notificationclick', event => {
  event.notification.close()
  // Opening a separate tab avoids navigating away from unsaved edits.
  event.waitUntil(self.clients.openWindow('/?notices=1'))
})

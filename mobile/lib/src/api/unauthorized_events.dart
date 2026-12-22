/*
 * 401 event seam (naslo-awk seam ②) - the subscription-list twin of
 * web/src/api/client.ts's on401. Subscription-style on purpose: the
 * client never hard-navigates; the app decides what an authz-epoch
 * refusal means (session stores die, screens re-render).
 *
 * The per-endpoint exception channel (lesson NX-0455/401-语义歧义:
 * a login-form 401 is a per-request credential refusal, NOT session
 * death) travels as the `skip401Event` flag on the call, same shape as
 * client.ts.
 */
typedef UnauthorizedListener = void Function(int status);

typedef UnauthorizedSubscription = void Function();

class UnauthorizedEvents {
  final Set<UnauthorizedListener> _listeners = <UnauthorizedListener>{};

  /// Subscribes to server-side 401 refusals from any call through the
  /// owning NasdClient. Returns the unsubscribe function.
  UnauthorizedSubscription subscribe(UnauthorizedListener cb) {
    _listeners.add(cb);
    return () => _listeners.remove(cb);
  }

  void raise(int status) {
    for (final cb in List.of(_listeners)) {
      try {
        cb(status);
      } on Object {
        // A listener failure must never mask the original API error.
      }
    }
  }
}

/** Remove a user's recent folders from this browser (on sign-out). Lazy import avoids a store cycle. */
export function forgetRecents(userId: string) {
  void import("./prefs").then(({ usePrefs }) =>
    usePrefs.setState((s) => {
      const d = s.byUser[userId];
      if (!d) return s;
      return { byUser: { ...s.byUser, [userId]: { ...d, recents: [] } } };
    }),
  );
}

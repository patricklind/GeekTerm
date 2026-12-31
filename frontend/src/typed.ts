/**
 * Passwords that a dialog has put in the keychain. When it closes, the ones that
 * were not saved are removed again; the core keeps those that are in use.
 */
export function typedSecrets(discard: (refs: string[]) => Promise<unknown>) {
  let refs: string[] = [], closed = false, saving: Promise<unknown> = Promise.resolve();
  const drop = (list: string[]) => { if (list.length) void discard(list).catch(() => {}); }; // tried again when GeekTerm quits
  return {
    /** One can arrive after the dialog has gone. */
    add: (ref: string) => { if (closed) drop([ref]); else refs.push(ref); },
    save: <T>(p: Promise<T>): Promise<T> => { saving = p; return p; },
    /** Waits for a save that is under way, as it may use them. */
    close: () => {
      closed = true;
      const list = refs;
      refs = [];
      if (list.length) void saving.catch(() => {}).then(() => drop(list));
    },
  };
}

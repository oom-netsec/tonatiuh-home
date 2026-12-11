import { homeLayout } from '#lib/home/layout.svelte';
import { forgetHome } from './readings';
import { api, onSessionLost, Failure, request, roleCan, type E } from '#lib/api/client';

type State = 'checking' | 'away' | 'inside' | 'no_network';

class Session {
  state = $state<State>('checking');
  data = $state.raw<E['Session'] | null>(null);
  /** Why it couldn't tell whether there is a session (503, no network) */
  reason = $state('');
  role = $derived(this.data?.role);
  isAdmin = $derived(this.role === 'admin');

  can = (operations: string) => roleCan(this.role, operations);

  async #enters(s: E['Session']) {
    await homeLayout.fetch();
    this.data = s;
    this.state = 'inside';
  }

  async look() {
    try {
      await this.#enters(await request(api.GET('/session')));
    } catch (f) {
      // A key or a password got in, or is getting in (waiting for the house), while this check was on its way: its answer is older.
      if (this.state === 'inside' || this.#entering) return;
      this.#no(f);
    }
  }

  #no(f: unknown) {
    this.data = null;
    this.state = f instanceof Failure && f.state === 401 ? 'away' : 'no_network';
    this.reason = f instanceof Failure && f.state ? f.message : '';
  }

  #entering = 0;
  async #withIt(p: Parameters<typeof request<E['Session']>>[0]) {
    this.#entering++;
    try {
      await this.#enters(await request(p));
    } catch (f) {
      if (this.state === 'checking') this.#no(f); // a session check it silenced still leaves an answer on screen
      throw f;
    } finally {
      this.#entering--;
    }
  }

  login(user: string, password: string) { return this.#withIt(api.POST('/session', { body: { user, password } })); }

  wallLogin(key: string) { return this.#withIt(api.POST('/session/wall', { body: { key } })); }

  async logout() {
    try {
      await request(api.DELETE('/session'));
    } finally {
      this.lose();
    }
  }

  lose() {
    homeLayout.forget();
    forgetHome();
    this.data = null;
    this.state = 'away';
  }

  async prefer(change: Partial<E['Preferences']>) {
    if (!this.data) return;
    const before = this.data;
    this.data = { ...before, preferences: { ...before.preferences, ...change } }; // shows instantly
    try {
      await request(api.PUT('/session/preferences', { body: this.data.preferences }));
    } catch (f) {
      this.data = before;
      throw f;
    }
  }
}

export const session = new Session();
onSessionLost(() => session.lose());

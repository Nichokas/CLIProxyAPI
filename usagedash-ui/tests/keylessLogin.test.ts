import { beforeEach, expect, mock, test } from 'bun:test';

// The server answers based on the key the client sends: '' stands for "no key".
let acceptsNoKey = true;
let sentKey = 'unset';
mock.module('@/services/api/client', () => ({
  apiClient: {
    setConfig: (config: { managementKey: string }) => {
      sentKey = config.managementKey;
    },
    getConnectionRevision: () => 1,
  },
}));
mock.module('../src/core/stores/useConfigStore', () => ({
  useConfigStore: {
    getState: () => ({
      clearCache: () => {},
      fetchConfig: async () => {
        if (sentKey === '' && !acceptsNoKey) throw Object.assign(new Error('401'), { status: 401 });
      },
    }),
  },
}));

const { useAuthStore } = await import('../src/core/stores/useAuthStore');

beforeEach(() => {
  useAuthStore.getState().logout(); // also forgets the previous restoreSession attempt
  useAuthStore.setState({ apiBase: 'https://usagedash.nich' });
});

test('a trusted client opens the panel without a key', async () => {
  acceptsNoKey = true;
  expect(useAuthStore.getState().hasRestorableSession()).toBe(true);
  expect(await useAuthStore.getState().restoreSession()).toBe(true);
  expect(useAuthStore.getState().isAuthenticated).toBe(true);
  expect(sentKey).toBe('');
});

test('a client outside trusted networks still gets the login form', async () => {
  acceptsNoKey = false;
  expect(await useAuthStore.getState().restoreSession()).toBe(false);
  expect(useAuthStore.getState().isAuthenticated).toBe(false);
  expect(sentKey).toBe('');
});

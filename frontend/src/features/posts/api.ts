/** The posts for the social networks. Only a person in the studio confirms one. */
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import type { AppState } from '@/features/connectors/api';
import type { CustomerName } from '@/features/customers/api';
import { api, http } from '@/lib/http';

export const POST_STATUSES = [
  'draft',
  'in_review',
  'approved',
  'scheduled',
  'publishing',
  'published',
  'failed',
  'unknown',
] as const;
export type PostStatus = (typeof POST_STATUSES)[number];

export interface Limits {
  bytes: number;
  width: number;
  height: number;
  narrowest: number;
  widest: number;
  shortest: number;
  longest: number;
  alt: number;
}

/** What a network takes in one kind of post. Zero is for what its documentation does not say. */
export interface Rules {
  kind: string;
  wordless: boolean;
  text: number;
  unit: 'letters' | 'utf16' | 'bytes' | 'emojis';
  hashtags: number;
  links: number;
  least: number;
  most: number;
  mixed: boolean;
  mostVideos: number;
  needsText: boolean;
  image: Limits | null;
  video: Limits | null;
  fetches: boolean;
}

/** Something that only one network asks about a post. */
export interface NetworkField {
  name: string;
  kind: 'text' | 'choice' | 'yes' | 'link';
  required: boolean;
  choices: string[];
  max: number;
  /** The choices are of each page, and the network is asked for them. */
  live: boolean;
}

export interface Network {
  name: string;
  title: string;
  docs: string;
  kinds: Rules[];
  fields: NetworkField[];
  perDay: number;
  /** It only publishes for everybody after it looks at the app. */
  approval: boolean;
  app: string;
  ready: boolean;
  /** It has files to choose, and nowhere to publish. */
  library: boolean;
}

export interface Problem {
  field: string;
  code: string;
  limit?: number | string | number[];
  /** Which file, from one. */
  file?: number;
}

export interface MediaRef {
  file: string;
  alt: string;
}

export interface MediaFile {
  ulid: string;
  name: string;
  kind: 'image' | 'video';
  type: string;
  bytes: number;
  width: number;
  height: number;
  seconds: number;
  origin: string;
  customerUlid: string | null;
  createdAt: string | null;
}

export interface PlaceSummary {
  ulid: string;
  network: string;
  /** Null when the page was taken away. */
  profileUlid: string | null;
  profileName: string;
  kind: string;
  status: PostStatus;
  error: string | null;
  errorReason: string | null;
  url: string | null;
  publishedAt: string | null;
  /** It was confirmed, and waits for a person again because somebody asked for a change. */
  held: boolean;
}

export interface PostSummary {
  ulid: string;
  title: string;
  customer: CustomerName | null;
  status: PostStatus;
  review: '' | 'asked' | 'approved' | 'changes';
  publishAt: string | null;
  text: string;
  files: MediaRef[];
  places: PlaceSummary[];
  updatedAt: string | null;
}

export interface Place extends PlaceSummary {
  text: string | null;
  options: Record<string, string>;
  finalText: string;
  sentText: string | null;
  problems: Problem[];
  /** Of exactly what a confirmation is about. */
  digest: string;
  confirmedBy: string | null;
  confirmedAt: string | null;
  asking: boolean;
}

export const canBeConfirmed = (place: Place) =>
  place.held || place.status === 'draft' || place.status === 'failed';

export interface PostNote {
  ulid: string;
  author: string;
  kind: 'asked' | 'approved' | 'changes' | 'comment';
  text: string;
  current: boolean;
  /** Somebody without an account wrote it, with the name that they typed. */
  viaLink: boolean;
  /** Who has a link reads it too. */
  shared: boolean;
  createdAt: string | null;
}

/** An address where a customer looks at some posts and answers, without an account. */
export interface PostLink {
  ulid: string;
  name: string;
  url: string;
  customer: CustomerName | null;
  posts: string[];
  hasPassword: boolean;
  lastDay: string | null;
  ended: boolean;
  /** It has something of another customer, and opens nothing until somebody saves it. */
  closed: boolean;
  createdAt: string | null;
}

export interface Post extends Omit<PostSummary, 'places'> {
  places: Place[];
  media: MediaFile[];
  notes: PostNote[];
  digest: string;
  canConfirm: boolean;
}

export interface PostPayload {
  customerUlid?: string | null;
  title: string;
  text: string;
  publishAt: string | null;
  files: MediaRef[];
  places: {
    profileUlid: string;
    kind: string;
    text: string | null;
    options: Record<string, string>;
  }[];
}

export interface Profile {
  ulid: string;
  network: string;
  name: string;
  customer: CustomerName | null;
  enabled: boolean;
  perDay: number;
  works: boolean;
  loginUlid: string | null;
}

export interface Login {
  ulid: string;
  service: string;
  title: string;
  identity: string | null;
  status: 'active' | 'expiring' | 'reconnect';
  errorReason: string | null;
  renewUntil: string | null;
  library: boolean;
}

export const SNIPPET_KINDS = ['hashtags', 'signature', 'variable'] as const;
export type SnippetKind = (typeof SNIPPET_KINDS)[number];

export interface Snippet {
  ulid: string;
  kind: SnippetKind;
  name: string;
  text: string;
  customer: CustomerName | null;
}

export interface Shelf {
  files: { id: string; name: string; kinds: ('image' | 'video')[]; changed: string }[];
  next: string;
}

export interface Choice {
  value: string;
  label: string;
}

const base = '/api/v1/posts';
const key = ['posts'] as const;

export interface PostFilters {
  from?: string;
  to?: string;
  undated?: boolean;
  customerUlid?: string;
  status?: string;
  network?: string;
}

/** A period is read whole, up to a thousand posts. */
async function listPosts(filters: PostFilters) {
  const query = new URLSearchParams();
  for (const [name, value] of Object.entries(filters)) {
    if (value) query.set(name, value === true ? '1' : value);
  }
  const posts: PostSummary[] = [];
  for (let page = 1; page <= 10; page++) {
    query.set('page', String(page));
    const { data, meta } = await http<PostSummary[]>(`${base}?${query}`);
    posts.push(...data);
    if (posts.length >= Number(meta?.total ?? 0) || data.length === 0) break;
  }
  return posts;
}

export const usePosts = (filters: PostFilters) =>
  useQuery({
    queryKey: [...key, 'list', filters],
    queryFn: () => listPosts(filters),
    placeholderData: (before) => before,
  });

const SOON = 5_000;

/**
 * When to ask for a post again: soon while something of it is on its way, and at its hour when it is
 * still to come. Once confirmed without a time it is on its way too, before the queue has begun.
 */
export function nextLook({ places, publishAt }: Pick<Post, 'places' | 'publishAt'>) {
  if (places.some(({ status, asking }) => status === 'publishing' || asking)) return SOON;
  if (!places.some(({ status }) => status === 'scheduled')) return false;
  const left = publishAt ? Date.parse(publishAt) - Date.now() : 0;
  // A browser forgets a wait of weeks, and a clock that is wrong is not worth more than this.
  return Math.min(Math.max(left, SOON), 60 * 60_000);
}

export const usePost = (ulid: string | undefined) =>
  useQuery({
    queryKey: [...key, 'one', ulid],
    queryFn: () => api.get<Post>(`${base}/${ulid}`),
    enabled: ulid !== undefined,
    refetchInterval: ({ state }) => (state.data ? nextLook(state.data) : false),
  });

export const useNetworks = () =>
  useQuery({
    queryKey: [...key, 'networks'],
    queryFn: () => api.get<Network[]>(`${base}/networks`),
    staleTime: 5 * 60_000,
  });

export const useProfiles = () =>
  useQuery({
    queryKey: [...key, 'profiles'],
    queryFn: () => api.get<Profile[]>(`${base}/profiles`),
  });

export const useChoices = (profile: string, enabled: boolean) =>
  useQuery({
    queryKey: [...key, 'choices', profile],
    queryFn: () => api.get<Record<string, Choice[]>>(`${base}/profiles/${profile}/choices`),
    enabled,
    staleTime: 60_000,
    retry: false,
  });

export const useSnippets = () =>
  useQuery({
    queryKey: [...key, 'snippets'],
    queryFn: () => api.get<Snippet[]>(`${base}/snippets`),
  });

/** What a post of the customer may have: theirs, and the ones of the organization. */
export const useFiles = (customer: string, enabled: boolean) =>
  useQuery({
    queryKey: [...key, 'files', customer],
    queryFn: () =>
      api.get<MediaFile[]>(`${base}/files?customerUlid=${encodeURIComponent(customer)}`),
    enabled,
  });

export const useLogins = () =>
  useQuery({ queryKey: [...key, 'logins'], queryFn: () => api.get<Login[]>(`${base}/logins`) });

export const useApps = (enabled: boolean) =>
  useQuery({
    queryKey: [...key, 'apps'],
    queryFn: () => api.get<AppState[]>(`${base}/apps`),
    enabled,
  });

export const usePages = (login: string) =>
  useQuery({
    queryKey: [...key, 'pages', login],
    queryFn: () =>
      api.get<{ reference: string; name: string; added: boolean }[]>(
        `${base}/logins/${login}/profiles`,
      ),
    retry: false,
  });

export const useShelf = (login: string | undefined, search: string, page: string) =>
  useQuery({
    queryKey: [...key, 'shelf', login, search, page],
    queryFn: () =>
      api.get<Shelf>(
        `${base}/logins/${login}/files?search=${encodeURIComponent(search)}&page=${encodeURIComponent(page)}`,
      ),
    enabled: login !== undefined,
    retry: false,
  });

/** One change may be in the calendar, in a post and in a page, so all of them are read again. */
function useChange<Sent, Answer>(change: (sent: Sent) => Promise<Answer>) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: change,
    onSettled: () => client.invalidateQueries({ queryKey: key }),
  });
}

/** What changes a post answers with it. */
function usePostChange<Sent>(change: (sent: Sent) => Promise<Post>) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: change,
    onSuccess: (post) => client.setQueryData([...key, 'one', post.ulid], post),
    onSettled: () => client.invalidateQueries({ queryKey: key }),
  });
}

export const useSavePost = () =>
  usePostChange(({ ulid, ...body }: PostPayload & { ulid?: string }) =>
    ulid ? api.patch<Post>(`${base}/${ulid}`, body) : api.post<Post>(base, body),
  );
export const useConfirmPost = (ulid: string) =>
  usePostChange((places: { ulid: string; digest: string }[]) =>
    api.post<Post>(`${base}/${ulid}/confirm`, { places }),
  );
export const useCancelPost = (ulid: string) =>
  usePostChange(() => api.post<Post>(`${base}/${ulid}/cancel`));
export const useNotePost = (ulid: string) =>
  usePostChange(
    (body: { kind: PostNote['kind']; text?: string; digest?: string; shared?: boolean }) =>
      api.post<Post>(`${base}/${ulid}/notes`, body),
  );
export const useLookAgain = (ulid: string) =>
  usePostChange((place: string) => api.post<Post>(`${base}/${ulid}/places/${place}/look`));
export const useResolve = (ulid: string) =>
  usePostChange(({ place, isOut }: { place: string; isOut: boolean }) =>
    api.post<Post>(`${base}/${ulid}/places/${place}/resolve`, { isOut }),
  );
export const usePostLinks = () =>
  useQuery({ queryKey: [...key, 'links'], queryFn: () => api.get<PostLink[]>(`${base}/links`) });
export const useSavePostLink = () =>
  useChange(
    ({
      ulid,
      ...body
    }: {
      ulid?: string;
      name: string;
      posts: string[];
      lastDay: string | null;
      /** Left out to keep the one that it has, and null for none. */
      password?: string | null;
    }) =>
      ulid
        ? api.patch<PostLink>(`${base}/links/${ulid}`, body)
        : api.post<PostLink>(`${base}/links`, body),
  );
export const useEndPostLink = () =>
  useChange((ulid: string) => api.delete(`${base}/links/${ulid}`));

export const useDeletePost = () => useChange((ulid: string) => api.delete(`${base}/${ulid}`));

export const useCaptions = () =>
  useMutation({
    mutationFn: (body: { ask: string; text: string; networks: string[] }) =>
      api.post<{ captions: string[] }>(`${base}/caption`, body).then(({ captions }) => captions),
  });

export const useSaveSnippet = () =>
  useChange(
    ({
      ulid,
      customerUlid,
      ...body
    }: {
      ulid?: string;
      kind: SnippetKind;
      name: string;
      text: string;
      customerUlid: string;
    }) =>
      ulid
        ? api.patch<Snippet>(`${base}/snippets/${ulid}`, body)
        : api.post<Snippet>(`${base}/snippets`, { ...body, customerUlid: customerUlid || null }),
  );
export const useDeleteSnippet = () =>
  useChange((ulid: string) => api.delete(`${base}/snippets/${ulid}`));

export const useUpload = (customer: string) =>
  useChange((file: File) => {
    const body = new FormData();
    body.set('file', file);
    if (customer) body.set('customerUlid', customer);
    return api.post<MediaFile>(`${base}/files`, body);
  });
export const useBring = (login: string, customer: string) =>
  useChange((body: { id: string; name: string; kind: string }) =>
    api.post<MediaFile>(`${base}/logins/${login}/files`, {
      ...body,
      customerUlid: customer || null,
    }),
  );
export const useDeleteFile = () => useChange((ulid: string) => api.delete(`${base}/files/${ulid}`));

export const useStartLogin = () =>
  useMutation({
    mutationFn: (body: { service: string; login?: string }) =>
      api.post<{ url: string }>(`${base}/logins`, body),
  });
export const finishLogin = (sent: { state: string; code: string }) =>
  api.post<Login>(`${base}/logins/finish`, sent);
export const useDisconnect = () =>
  useChange((ulid: string) => api.delete(`${base}/logins/${ulid}`));

export const useAddProfile = () =>
  useChange((body: { login: string; reference: string; customerUlid: string | null }) =>
    api.post<Profile>(`${base}/profiles`, body),
  );
export const useChangeProfile = () =>
  useChange(
    ({
      ulid,
      ...body
    }: {
      ulid: string;
      enabled?: boolean;
      perDay?: number;
      customerUlid?: string | null;
    }) => api.patch<Profile>(`${base}/profiles/${ulid}`, body),
  );
export const useRemoveProfile = () =>
  useChange((ulid: string) => api.delete(`${base}/profiles/${ulid}`));

export const useSaveApp = () =>
  useChange(
    ({
      app,
      ...body
    }: {
      app: string;
      clientId: string;
      clientSecret: string;
      fields: Record<string, string>;
    }) => api.put<AppState>(`${base}/apps/${app}`, body),
  );
export const useForgetApp = () => useChange((app: string) => api.delete(`${base}/apps/${app}`));

export const contentOf = (file: string) => `${base}/files/${file}/content`;

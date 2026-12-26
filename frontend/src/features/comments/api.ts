import { api, http } from '@/lib/http';

export interface Person {
  ulid: string;
  name: string;
}

export interface Comment {
  ulid: string;
  text: string;
  /** Null after they left, and for a customer when `team`. */
  author: Person | null;
  /** Written by the organization, whose people a customer is not told. */
  team: boolean;
  mentions: Person[];
  editedAt: string | null;
  createdAt: string;
  mine: boolean;
  deletable: boolean;
}

export interface Conversation extends Comment {
  /** A widget, the id of a text, or empty for the whole dashboard. */
  about: string;
  /** The name of the card that it is about, or empty. */
  card: string;
  /** What it is about is not on the dashboard any more. */
  gone: boolean;
  shared: boolean;
  resolvedAt: string | null;
  resolvedBy: Person | null;
  resolvable: boolean;
  /** Who asks is told by email of what is written. */
  following: boolean;
  replies: Comment[];
}

export interface ConversationPage {
  items: Conversation[];
  page: number;
  perPage: number;
  total: number;
  /** The conversations that go on, by what they are about. */
  open: Record<string, number>;
  /** Who a conversation may be shared with, for who may do it. */
  customer: Person | null;
}

export interface Asked {
  draft?: boolean;
  resolved?: boolean;
  /** Undefined is for all of them, and empty for the ones about the whole dashboard. */
  about?: string;
  comment?: string;
}

export interface Written {
  text: string;
  mentions?: string[];
  about?: string;
  replyTo?: string;
  shared?: boolean;
}

export type Changed = Partial<Pick<Written, 'text' | 'mentions' | 'shared'>> & {
  resolved?: boolean;
  following?: boolean;
};

const base = (dashboard: string) => `/api/v1/dashboards/${dashboard}/comments`;

function queryOf(asked: Record<string, string | boolean | number | undefined>): string {
  const query = new URLSearchParams();
  for (const [name, value] of Object.entries(asked)) {
    if (value !== undefined && value !== false)
      query.set(name, value === true ? '1' : String(value));
  }
  const written = query.toString();
  return written ? `?${written}` : '';
}

export const commentsApi = {
  list: async (dashboard: string, asked: Asked, page: number): Promise<ConversationPage> => {
    const { data, meta } = await http<Conversation[]>(
      `${base(dashboard)}${queryOf({ ...asked, page: page > 1 ? page : undefined })}`,
    );
    return { items: data, ...(meta as unknown as Omit<ConversationPage, 'items'>) };
  },
  people: (
    dashboard: string,
    asked: { search: string; about?: string; replyTo?: string; draft?: boolean },
  ) => api.get<Person[]>(`${base(dashboard)}/people${queryOf(asked)}`),
  write: (dashboard: string, sent: Written & { draft?: boolean }) =>
    api.post<Conversation>(base(dashboard), sent),
  change: (dashboard: string, comment: string, sent: Changed & { draft?: boolean }) =>
    api.patch<Conversation>(`${base(dashboard)}/${comment}`, sent),
  remove: (dashboard: string, comment: string, draft?: boolean) =>
    api.delete<null>(`${base(dashboard)}/${comment}${queryOf({ draft })}`),
};

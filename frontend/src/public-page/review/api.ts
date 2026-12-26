import type { Brand, Look } from '@/shared/look';
import { LinkClient } from '../api';

export interface ReviewPlace {
  network: string;
  /** The name of the network, as people know it. */
  title: string;
  name: string;
  kind: string;
  heading: string;
  text: string;
  link: string;
  url: string | null;
}

export interface ReviewNote {
  ulid: string;
  author: string;
  kind: 'asked' | 'approved' | 'changes' | 'comment';
  text: string;
  /** It came through this link, and not from the team. */
  mine: boolean;
  current: boolean;
  createdAt: string | null;
}

export interface ReviewPost {
  ulid: string;
  publishAt: string | null;
  /** Of a post that goes nowhere yet. Each place has its own. */
  text: string;
  state: 'waiting' | 'approved' | 'changes' | 'published';
  places: ReviewPlace[];
  media: {
    address: string;
    kind: 'image' | 'video';
    alt: string;
    width: number;
    height: number;
  }[];
  notes: ReviewNote[];
  /** Of what is on the screen. An approval is of it, and of nothing that comes later. */
  digest: string;
}

export interface Review {
  name: string;
  locale: string | null;
  timezone: string | null;
  look?: Look;
  brand?: Brand;
  posts: ReviewPost[];
}

export interface Answer {
  kind: 'approved' | 'changes' | 'comment';
  name: string;
  text: string;
  digest: string;
}

export class ReviewApi extends LinkClient {
  constructor(apiBase: string, token: string) {
    super(apiBase, 'post-links', token);
  }

  async read(): Promise<Review> {
    return (await this.get<Review>('')).data;
  }

  async answer(post: string, answer: Answer): Promise<Review> {
    const response = await this.send(`/posts/${encodeURIComponent(post)}/notes`, answer);
    return ((await response.json()) as { data: Review }).data;
  }
}

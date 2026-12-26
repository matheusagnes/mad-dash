import { config } from 'zod/v4/core';

// It would try to write code of its own while the page runs, which the policy of the server
// refuses. It decides that when a schema is made, so this comes before whatever makes one.
config({ jitless: true });

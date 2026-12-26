#!/usr/bin/env node
import { Problem, Refused } from './api';
import { run } from './commands';
import { shown } from './files';

run(process.argv.slice(2)).catch((error: unknown) => {
  if (!(error instanceof Problem)) throw error;
  process.stderr.write(`${shown(error.message)}\n`);
  if (error instanceof Refused && error.details != null) {
    process.stderr.write(`${error.code} ${JSON.stringify(error.details, null, 2)}\n`);
  }
  process.exitCode = 1;
});

'use strict';

const { trigger } = require('./src/event');
const file = require('./src/file');
const lists = require('./src/lists');
const { search } = require('./src/numbers');

module.exports = {
  version: require('./package.json').version,
  platformVersion: require('zapier-platform-core').version,
  authentication: require('./src/authentication'),
  triggers: { [trigger.key]: trigger, dashboards: lists.dashboards, analyses: lists.analyses },
  creates: { [file.create.key]: file.create },
  searches: { [search.key]: search },
  hydrators: { download: file.download },
};

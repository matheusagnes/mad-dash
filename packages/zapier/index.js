'use strict';

const { trigger } = require('./src/event');
const file = require('./src/file');
const lists = require('./src/lists');

module.exports = {
  version: require('./package.json').version,
  platformVersion: require('zapier-platform-core').version,
  authentication: require('./src/authentication'),
  triggers: { [trigger.key]: trigger, dashboards: lists.dashboards, analyses: lists.analyses },
  creates: { [file.create.key]: file.create },
  hydrators: { download: file.download },
};

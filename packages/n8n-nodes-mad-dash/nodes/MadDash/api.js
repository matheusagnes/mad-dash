'use strict';

const { createHmac, timingSafeEqual } = require('node:crypto');

const EVENTS = {
  'alert.triggered': 'An Alert Went Off',
  'subscription.sent': 'A Report Was Sent',
  'file.ready': 'A File Is Ready',
  'file.failed': 'A File Could Not Be Made',
  'file.downloaded': 'Somebody Took a File',
  'dashboard.created': 'A Dashboard Was Made',
  'dashboard.published': 'A Dashboard Was Published',
  'dashboard.viewed': 'Somebody Saw a Dashboard',
  'dashboard.deleted': 'A Dashboard Was Deleted',
  'dashboard.link_opened': 'A Public Link Was Opened',
  'dashboard.link_closed': 'A Public Link Was Closed',
  'member.added': 'A Person Joined',
  'member.removed': 'A Person Left',
  'account.connected': 'An Account of Another Service Was Connected',
  'post.created': 'A Post Was Made',
  'post.changed': 'A Post Was Changed',
  'post.approved': 'A Post Was Approved',
  'post.scheduled': 'A Person Confirmed that a Post Goes Out',
  'post.published': 'A Post Was Published',
  'post.failed': 'A Post Did Not Go Out, or Nobody Knows',
  'post.deleted': 'A Post Was Deleted',
};

/** Asks the API with the credentials of the node. The key goes to no other address. */
async function call(node, method, path, options = {}) {
  const { url } = await node.getCredentials('madDashApi');

  return node.helpers.httpRequestWithAuthentication.call(node, 'madDashApi', {
    method,
    url: `${url.replace(/\/+$/, '')}/api/v1${path}`,
    json: true,
    ...options,
  });
}

/** Two signatures come for a day after the secret is changed, and one of them is right. */
function isSigned(body, header, secret) {
  if (!body || !secret) return false;
  const right = Buffer.from(`sha256=${createHmac('sha256', secret).update(body).digest('hex')}`);

  return String(header ?? '')
    .split(', ')
    .some((one) => {
      const given = Buffer.from(one);

      return given.length === right.length && timingSafeEqual(given, right);
    });
}

module.exports = { EVENTS, call, isSigned };

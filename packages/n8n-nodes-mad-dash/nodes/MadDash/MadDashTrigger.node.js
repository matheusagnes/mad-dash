'use strict';

const { EVENTS, call, isSigned } = require('./api');

const statusOf = (error) => Number(error.httpCode ?? error.statusCode ?? error.response?.status);

class MadDashTrigger {
  description = {
    displayName: 'mad-dash Trigger',
    name: 'madDashTrigger',
    icon: 'file:madDash.svg',
    group: ['trigger'],
    version: 1,
    subtitle: '={{$parameter["events"].join(", ")}}',
    description: 'Starts when an alert goes off, a report is sent, a file is ready, or a dashboard is published',
    defaults: { name: 'mad-dash Trigger' },
    inputs: [],
    outputs: ['main'],
    credentials: [{ name: 'madDashApi', required: true }],
    webhooks: [{ name: 'default', httpMethod: 'POST', responseMode: 'onReceived', path: 'webhook' }],
    properties: [
      {
        displayName: 'Events',
        name: 'events',
        type: 'multiOptions',
        required: true,
        default: [],
        options: Object.entries(EVENTS).map(([value, name]) => ({ name, value })),
      },
    ],
  };

  webhookMethods = {
    default: {
      async checkExists() {
        const kept = this.getWorkflowStaticData('node');
        if (!kept.ulid) return false;
        try {
          const { data } = await call(this, 'GET', `/webhooks/${encodeURIComponent(kept.ulid)}`);
          // One that mad-dash turned off receives nothing, so it is made again.
          if (data.enabled) return true;
          await call(this, 'DELETE', `/webhooks/${encodeURIComponent(kept.ulid)}`);
        } catch (error) {
          if (statusOf(error) !== 404) throw error;
        }
        delete kept.ulid;
        delete kept.secret;

        return false;
      },

      async create() {
        const { data } = await call(this, 'POST', '/webhooks', {
          body: {
            name: `n8n: ${this.getWorkflow().name ?? ''}`.slice(0, 80),
            url: this.getNodeWebhookUrl('default'),
            events: this.getNodeParameter('events'),
          },
        });
        Object.assign(this.getWorkflowStaticData('node'), { ulid: data.ulid, secret: data.secret });

        return true;
      },

      async delete() {
        const kept = this.getWorkflowStaticData('node');
        if (kept.ulid) {
          try {
            await call(this, 'DELETE', `/webhooks/${encodeURIComponent(kept.ulid)}`);
          } catch (error) {
            if (statusOf(error) !== 404) return false;
          }
        }
        delete kept.ulid;
        delete kept.secret;

        return true;
      },
    },
  };

  async webhook() {
    const { rawBody } = this.getRequestObject();
    const { secret } = this.getWorkflowStaticData('node');
    if (!isSigned(rawBody, this.getHeaderData()['x-maddash-signature'], secret)) {
      this.getResponseObject().status(401).send('Unauthorized').end();

      return { noWebhookResponse: true };
    }

    return { workflowData: [this.helpers.returnJsonArray(this.getBodyData())] };
  }
}

module.exports = { MadDashTrigger };

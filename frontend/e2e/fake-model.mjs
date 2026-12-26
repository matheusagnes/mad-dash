/**
 * A language model that costs nothing and always does the same, for assistant.spec.ts. It
 * speaks the protocol of OpenRouter, and reads the conversation as a real one would: what the
 * tools gave is where it finds the dashboard to publish.
 *
 *   node e2e/fake-model.mjs <port>
 */
import { createServer } from 'node:http';

function answerTo(messages) {
  const last = messages.at(-1);
  if (last.role === 'tool') {
    if (last.content.includes('"denied":true'))
      return { content: 'As you wish. Nothing was **published**.' };
    if (last.content.includes('"version"')) return { content: 'It is **published**.' };

    return { content: 'I looked, and **Sales Demo** is there.' };
  }
  if (/publish/i.test(String(last.content))) {
    const found = messages
      .filter((message) => message.role === 'tool')
      .flatMap((message) => [
        ...message.content.matchAll(/"ulid":"(\w{26})"[^{}]*?"name":"Sales Demo"/g),
      ])
      .at(-1);

    return { tool: 'publish_dashboard', arguments: { dashboardUlid: found?.[1] ?? 'not found' } };
  }

  return { tool: 'list_dashboards', arguments: {} };
}

let calls = 0;

createServer(async (request, response) => {
  if (request.method === 'GET') {
    response.end(JSON.stringify({ data: [{ id: 'fake/model', name: 'Fake' }] }));

    return;
  }
  let body = '';
  for await (const chunk of request) body += chunk;
  const answer = answerTo(JSON.parse(body).messages);
  const send = (choice) => response.write(`data: ${JSON.stringify({ choices: [choice] })}\n\n`);

  response.setHeader('Content-Type', 'text/event-stream');
  if (answer.tool) {
    calls += 1;
    send({
      delta: {
        tool_calls: [
          {
            index: 0,
            id: `call_${calls}`,
            function: { name: answer.tool, arguments: JSON.stringify(answer.arguments) },
          },
        ],
      },
    });
  } else {
    for (const word of answer.content.split(/(?<= )/)) send({ delta: { content: word } });
  }
  send({ delta: {}, finish_reason: answer.tool ? 'tool_calls' : 'stop' });
  response.end('data: [DONE]\n\n');
}).listen(Number(process.argv[2]), '127.0.0.1');

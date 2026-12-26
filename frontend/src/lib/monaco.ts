/**
 * The parts of Monaco that writing SQL takes. They come with the page: the editor asks another
 * company for them otherwise, and the policy of the server lets nothing from outside run.
 */
import 'monaco-editor/editor/browser/coreCommands.js';
import 'monaco-editor/editor/contrib/bracketMatching/browser/bracketMatching.js';
import 'monaco-editor/editor/contrib/caretOperations/browser/caretOperations.js';
import 'monaco-editor/editor/contrib/clipboard/browser/clipboard.js';
import 'monaco-editor/editor/contrib/comment/browser/comment.js';
import 'monaco-editor/editor/contrib/contextmenu/browser/contextmenu.js';
import 'monaco-editor/editor/contrib/cursorUndo/browser/cursorUndo.js';
import 'monaco-editor/editor/contrib/find/browser/findController.js';
import 'monaco-editor/editor/contrib/folding/browser/folding.js';
import 'monaco-editor/editor/contrib/hover/browser/hoverContribution.js';
import 'monaco-editor/editor/contrib/indentation/browser/indentation.js';
import 'monaco-editor/editor/contrib/linesOperations/browser/linesOperations.js';
import 'monaco-editor/editor/contrib/multicursor/browser/multicursor.js';
import 'monaco-editor/editor/contrib/snippet/browser/snippetController2.js';
import 'monaco-editor/editor/contrib/suggest/browser/suggestController.js';
import 'monaco-editor/editor/contrib/toggleTabFocusMode/browser/toggleTabFocusMode.js';
import 'monaco-editor/editor/contrib/tokenization/browser/tokenization.js';
import 'monaco-editor/editor/contrib/wordHighlighter/browser/wordHighlighter.js';
import 'monaco-editor/editor/contrib/wordOperations/browser/wordOperations.js';
import 'monaco-editor/editor/common/standaloneStrings.js';
import 'monaco-editor/languages/definitions/sql/register.js';
import EditorWorker from 'monaco-editor/editor/editor.worker.js?worker';
import * as monaco from 'monaco-editor/editor/editor.api.js';

// The words and the texts of SQL are hard to read over the background of its own themes.
monaco.editor.defineTheme('md-light', {
  base: 'vs',
  inherit: true,
  colors: {},
  rules: [
    { token: 'operator.sql', foreground: '5b6776' },
    { token: 'string.sql', foreground: 'b91c1c' },
    { token: 'predefined.sql', foreground: 'a21caf' },
  ],
});
monaco.editor.defineTheme('md-dark', {
  base: 'vs-dark',
  inherit: true,
  colors: {},
  rules: [
    { token: 'operator.sql', foreground: 'a3b1c2' },
    { token: 'string.sql', foreground: 'f19999' },
  ],
});

window.MonacoEnvironment = { getWorker: () => new EditorWorker() };

export { monaco };

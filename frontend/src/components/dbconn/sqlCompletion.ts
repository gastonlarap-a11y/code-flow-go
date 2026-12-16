import { monaco } from "../../lib/monacoEditor";
import { complete, indexOf, type SuggestionKind } from "../../lib/dbbrowse/sqlComplete";
import { useDbBrowserStore } from "../../state/dbBrowserStore";
import type { DbmlDriver } from "../../types/domain";

/**
 * Monaco's side of the console's completion (26-db-browser.md DBB-014). One provider for the `sql`
 * language, registered once; each console's model is mapped to its connection, and the schema is
 * read from the store on every request, so a schema read again is used on the next keystroke.
 */
const owners = new Map<string, { connectionId: string; driver: DbmlDriver }>();
let installed = false;

/** Columns, then tables, schemas, functions and keywords; within a kind, the order offered. */
const RANK: Record<SuggestionKind, string> = { column: "0", table: "1", schema: "2", function: "3", keyword: "4" };

function install() {
  if (installed) return;
  installed = true;
  // Read here, not at load: the enum exists only once Monaco does.
  const KIND: Record<SuggestionKind, number> = {
    column: monaco.languages.CompletionItemKind.Field,
    table: monaco.languages.CompletionItemKind.Class,
    schema: monaco.languages.CompletionItemKind.Module,
    function: monaco.languages.CompletionItemKind.Function,
    keyword: monaco.languages.CompletionItemKind.Keyword,
  };
  monaco.languages.registerCompletionItemProvider("sql", {
    triggerCharacters: [".", " "],
    provideCompletionItems: (model, position) => {
      const owner = owners.get(model.uri.toString());
      if (!owner) return { suggestions: [] };
      const state = useDbBrowserStore.getState().schemas[owner.connectionId];
      const index = state?.status === "ready" ? indexOf(state.snapshot) : null;

      const answer = complete(index, model.getValue(), model.getOffsetAt(position), owner.driver);
      const word = model.getWordUntilPosition(position);
      const range = {
        startLineNumber: position.lineNumber,
        endLineNumber: position.lineNumber,
        startColumn: word.startColumn,
        endColumn: position.column,
      };
      return {
        incomplete: answer.incomplete,
        suggestions: answer.items.map((item, i) => ({
          label: { label: item.label, description: item.detail },
          kind: KIND[item.kind],
          detail: item.detail,
          insertText: item.insert,
          // Monaco filters on this; with a qualified insert it must still match what was typed.
          filterText: item.label,
          sortText: `${RANK[item.kind]}${String(i).padStart(4, "0")}`,
          range,
        })),
      };
    },
  });
}

/** Completes a console's model from its connection's schema, until the returned function runs. */
export function attachCompletion(model: { uri: { toString(): string } }, connectionId: string, driver: DbmlDriver): () => void {
  install();
  const key = model.uri.toString();
  owners.set(key, { connectionId, driver });
  return () => {
    owners.delete(key);
  };
}

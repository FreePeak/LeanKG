// The words a person reads for what the server calls by another name.
const SEMANTIC = /\bsemantic\b/gi;

/** A label the server wrote. */
export const serverWords = (label: string) => label.replace(SEMANTIC, (w) => (w.charAt(0) === 'S' ? 'Meaning' : 'meaning'));

export const actionWord = (action: string) => serverWords(action || 'search').replace(/_/g, ' ');

/** Only the sentence the server puts where no question was recorded; a real question is left as asked. */
export const questionWords = (q: string) => (/ look-up \(the question was not recorded\)$/.test(q) ? serverWords(q) : q);

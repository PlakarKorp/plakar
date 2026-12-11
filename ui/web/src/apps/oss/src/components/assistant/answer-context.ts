import { createContext, use } from "react";

import { RestorePointRef } from "~/hooks/use-restore-point-refs";

type Answer = {
  // The restore points the answer can name, by short ID.
  refs: Map<string, RestorePointRef>;
  // Gives a table the width it needs, where there is room for it.
  onFitTable?: (width: number) => void;
};

export const AnswerContext = createContext<Answer>({ refs: new Map() });

export const useAnswer = () => use(AnswerContext);

-- +goose Up

-- The seeded descriptions sent the model to ask_question even for
-- multiple-choice questions: ask_question claimed the whole "gather
-- information" case while pick_one and multi_select had one line each. Each
-- now says when to use the others. Seeded definitions can be edited like any
-- other, so only a description still as it was seeded is changed.
UPDATE task_definition SET
    description = 'Ask the user a free-form question and collect their typed answer. Use only when the answer is genuinely open-ended text; when the sensible answers form a set of options - even a partial one - use pick_one or multi_select instead. If your question would include a list of examples, use pick_one or multi_select with those examples as the options. Merely asking a question in a chat message will not present the user with a dialog to respond - use this task to actually collect an answer.',
    updated_at = datetime('now', 'subsec')
WHERE name = 'ask_question'
  AND description = 'Ask a question to the user. Make sure to use this tool when you need to gather additional information from the user since merely asking the question will not present a dialog to the user allowing them to respond.';

UPDATE task_definition SET
    description = 'Ask the user to choose exactly one option from a provided list. Prefer this over ask_question whenever the answer should be one of a set of options. You can include an "Other" choice if all options are not known. Merely asking a question in a chat message will not present the user with a dialog to respond - use this task to actually collect an answer.',
    updated_at = datetime('now', 'subsec')
WHERE name = 'pick_one'
  AND description = 'Ask the user to choose exactly one option from a provided list.';

UPDATE task_definition SET
    description = 'Ask the user to choose one or more options from a provided list. Prefer this over ask_question whenever the user may select several options from a set. If your ask_question text would include a list of examples, use this instead, with those examples as the options. You should include an "Other" choice if all options are not known. Merely asking a question in a chat message will not present the user with a dialog to respond - use this task to actually collect an answer.',
    updated_at = datetime('now', 'subsec')
WHERE name = 'multi_select'
  AND description = 'Ask the user to choose one or more options from a provided list.';

-- +goose Down

-- Only a description still as this migration left it goes back.
UPDATE task_definition SET
    description = 'Ask a question to the user. Make sure to use this tool when you need to gather additional information from the user since merely asking the question will not present a dialog to the user allowing them to respond.',
    updated_at = datetime('now', 'subsec')
WHERE name = 'ask_question'
  AND description = 'Ask the user a free-form question and collect their typed answer. Use only when the answer is genuinely open-ended text; when the sensible answers form a set of options - even a partial one - use pick_one or multi_select instead. If your question would include a list of examples, use pick_one or multi_select with those examples as the options. Merely asking a question in a chat message will not present the user with a dialog to respond - use this task to actually collect an answer.';

UPDATE task_definition SET
    description = 'Ask the user to choose exactly one option from a provided list.',
    updated_at = datetime('now', 'subsec')
WHERE name = 'pick_one'
  AND description = 'Ask the user to choose exactly one option from a provided list. Prefer this over ask_question whenever the answer should be one of a set of options. You can include an "Other" choice if all options are not known. Merely asking a question in a chat message will not present the user with a dialog to respond - use this task to actually collect an answer.';

UPDATE task_definition SET
    description = 'Ask the user to choose one or more options from a provided list.',
    updated_at = datetime('now', 'subsec')
WHERE name = 'multi_select'
  AND description = 'Ask the user to choose one or more options from a provided list. Prefer this over ask_question whenever the user may select several options from a set. If your ask_question text would include a list of examples, use this instead, with those examples as the options. You should include an "Other" choice if all options are not known. Merely asking a question in a chat message will not present the user with a dialog to respond - use this task to actually collect an answer.';

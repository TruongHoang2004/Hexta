"""One LangChain structured model path for Gemini, OpenAI and Anthropic."""

import json
from inspect import isawaitable

from langchain.chat_models import init_chat_model
from langchain_core.messages import HumanMessage, SystemMessage
from langsmith import tracing_context

from hexta_ai.providers.base import INSTRUCTIONS, ProviderError, StructuredProvider, Usage

# Provider stop reasons meaning the model declined or was filtered; mapped to a handoff, never retried.
REFUSALS = {"refusal", "content_filter", "SAFETY", "PROHIBITED_CONTENT", "BLOCKLIST", "SPII", "RECITATION"}
COMPLETE = {"STOP", "stop", "end_turn", "completed"}

# Keys of the answer context that belong to the session (cacheable across turns), in prompt order.
SESSION_KEYS = ("conversation_summary", "conversation")
TENANT_KEYS = ("shop_instructions", "knowledge")

MODEL_PROVIDERS = {"gemini": "google_genai", "openai": "openai", "anthropic": "anthropic"}


class LangChainProvider(StructuredProvider):
    def __init__(self, name, config, chat_model=None):
        super().__init__(config)
        self.name = name
        if chat_model is None:
            options = {
                "api_key": config.api_key,
                "max_tokens": config.max_output_tokens,
                "timeout": config.timeout,
                "max_retries": 0,
            }
            if name == "gemini":
                # This integration maps max_retries to Google's TOTAL attempts.
                # Zero selects the SDK default; one means no repeat request.
                options.update(max_retries=1, vertexai=False, temperature=config.temperature)
            elif name == "openai":
                options.update(use_responses_api=True, store=False, temperature=config.temperature)
            self.chat_model = init_chat_model(config.model, model_provider=MODEL_PROVIDERS[name], **options)
        else:
            self.chat_model = chat_model

    def system_message(self, instructions):
        if self.name == "anthropic":
            # Stable system prompt first, marked as a cache breakpoint; variable context follows it.
            return SystemMessage(content=[{"type": "text", "text": instructions,
                                           "cache_control": {"type": "ephemeral"}}])
        return SystemMessage(content=instructions)

    def user_message(self, payload):
        """The JSON payload. For Anthropic, its stable leading parts become separate blocks, each a cache breakpoint:
        the tenant part (the shop's instructions, plus knowledge when the graph put it before the session: a tenant's
        whole catalog, identical across its questions), then the session part (summary and recent conversation,
        identical across a chat's turns). The rest follows uncached; searched knowledge, which changes with every
        question, stays there. With the system prompt that is at most 3 of Anthropic's 4 breakpoints."""
        if self.name == "anthropic":
            context = json.loads(payload)
            keys = list(context)
            first_session = min((keys.index(k) for k in SESSION_KEYS if k in context), default=len(keys))
            tenant = tuple(k for k in TENANT_KEYS if k in context and keys.index(k) < first_session)
            leading = (tenant, SESSION_KEYS)
            blocks = []
            for keys in leading:
                part = {k: context[k] for k in keys if k in context}
                if any(part.values()):
                    blocks.append({"type": "text", "text": json.dumps(part, ensure_ascii=False),
                                   "cache_control": {"type": "ephemeral"}})
                    for k in part:
                        del context[k]
            if blocks:
                return HumanMessage(content=[*blocks, {"type": "text", "text": json.dumps(context, ensure_ascii=False)}])
        return HumanMessage(content=payload)

    async def _request(self, schema, payload, instructions=INSTRUCTIONS):
        structured = self.chat_model.with_structured_output(schema, method="json_schema", include_raw=True)
        with tracing_context(enabled=False):
            response = await structured.ainvoke(
                [self.system_message(instructions), self.user_message(payload)],
                config={"callbacks": []},
            )
        raw = response.get("raw")
        metadata = getattr(raw, "response_metadata", None) or {}
        finish = metadata.get("finish_reason") or metadata.get("stop_reason") or metadata.get("status")
        if finish in REFUSALS:
            raise ProviderError("LLM_REFUSAL")
        if response.get("parsing_error") is not None or response.get("parsed") is None:
            raise ProviderError("LLM_INVALID_OUTPUT")
        if finish is not None and finish not in COMPLETE:
            raise ProviderError("LLM_INVALID_OUTPUT")
        usage = raw.usage_metadata
        if not usage:
            return response["parsed"], Usage(estimated=True)
        details = usage.get("input_token_details") or {}
        return response["parsed"], Usage(input_tokens=usage["input_tokens"], output_tokens=usage["output_tokens"],
                                         cached_input_tokens=int(details.get("cache_read") or 0))

    async def close(self):
        # LangChain integrations have no common close protocol. Close only clients
        # already created by this model; never instantiate a lazy client to close it.
        closer = getattr(self.chat_model, "aclose", None)
        if closer:
            await closer()
            return
        for name in ("root_async_client", "root_client", "_async_client", "_client"):
            client = vars(self.chat_model).get(name)
            if client is not None:
                result = client.close()
                if isawaitable(result):
                    await result

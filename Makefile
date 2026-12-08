build:
	docker build --provenance=false -tcr.yandex/crpbjrij9hsbb1q5fj6s/bot-gigachat-gpt .

push:
	docker push cr.yandex/crpbjrij9hsbb1q5fj6s/bot-gigachat-gpt

deploy: build push

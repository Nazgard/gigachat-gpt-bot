build:
	docker build -t cr.yandex/crpbjrij9hsbb1q5fj6s/bot-yandex-gpt .

push:
	docker push cr.yandex/crpbjrij9hsbb1q5fj6s/bot-yandex-gpt

deploy: build push
package helpers

type (
	MessageInterface map[string]interface{}
	messageMap       map[string]string
)

func Message(message string) messageMap {
	return messageMap{
		"message": message,
	}
}

func Response(key string, value interface{}) MessageInterface {
	return MessageInterface{
		key: value,
	}
}
